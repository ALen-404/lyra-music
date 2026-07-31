package provider

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"path"
	"strings"
	"time"
)

const replicateAPI = "https://api.replicate.com/v1"

// Replicate runs models hosted on replicate.com using the caller's own API
// token (BYOK). Nothing is billed to the Lyra deployment itself.
type Replicate struct {
	Token  string
	Client *http.Client
	// Catalog maps a Lyra model ID to its Replicate coordinates. Override it
	// with LYRA_REPLICATE_MODELS to add models without recompiling.
	Catalog []ReplicateModel
}

// ReplicateModel binds one Lyra model ID to a Replicate model and describes how
// to translate a Request into that model's input schema.
type ReplicateModel struct {
	ID     string  `json:"id"`
	Label  string  `json:"label"`
	Desc   string  `json:"description"`
	Slug   string  `json:"slug"`    // "owner/name"
	Ver    string  `json:"version"` // optional pinned version hash
	MaxSec float64 `json:"maxSec"`
	// Mapper selects the input-schema translation. See buildInput.
	Mapper string `json:"mapper"` // "musicgen" | "acestep" | "generic"
	// CostPerRunUSD is a published list price, not a measurement. Replicate
	// bills by the second on hardware it chooses, so treat this as the estimate
	// it is, and override it with LYRA_REPLICATE_MODELS when it drifts.
	CostPerRunUSD *float64 `json:"costPerRunUsd,omitempty"`
}

// DefaultReplicateModels is a starting catalog. Replicate model slugs and their
// input schemas change over time — verify against the model page before
// relying on one, and override via LYRA_REPLICATE_MODELS if a slug has moved.
var DefaultReplicateModels = []ReplicateModel{
	{
		ID: "musicgen", Label: "MusicGen (Meta)",
		Desc:   "Instrumental only. Reliable and well documented; a good smoke test.",
		Slug:   "meta/musicgen",
		MaxSec: 30, Mapper: "musicgen",
	},
	{
		ID: "ace-step", Label: "ACE-Step",
		Desc:   "Full songs with vocals. Set LYRA_REPLICATE_MODELS to pin a version.",
		Slug:   "lucataco/ace-step",
		MaxSec: 240, Mapper: "acestep",
	},
}

func NewReplicate(token string, catalog []ReplicateModel) *Replicate {
	if len(catalog) == 0 {
		catalog = DefaultReplicateModels
	}
	return &Replicate{
		Token:   token,
		Client:  &http.Client{Timeout: 60 * time.Second},
		Catalog: catalog,
	}
}

func (r *Replicate) Name() string     { return "replicate" }
func (r *Replicate) Configured() bool { return r.Token != "" }

func (r *Replicate) Models() []Model {
	out := make([]Model, 0, len(r.Catalog))
	for _, m := range r.Catalog {
		out = append(out, Model{
			ID: m.ID, Label: m.Label, Description: m.Desc,
			MaxSec:         m.MaxSec,
			SupportsLyrics: m.Mapper == "acestep",
			CostPerRunUSD:  m.CostPerRunUSD,
		})
	}
	return out
}

func (r *Replicate) lookup(id string) (ReplicateModel, bool) {
	for _, m := range r.Catalog {
		if m.ID == id {
			return m, true
		}
	}
	return ReplicateModel{}, false
}

// buildInput translates Lyra's provider-agnostic Request into the input object
// a specific Replicate model expects. This is the only place per-model
// knowledge lives; adding a model is usually a new case here plus a catalog row.
func buildInput(m ReplicateModel, req Request) map[string]any {
	dur := req.DurationSec
	if m.MaxSec > 0 && dur > m.MaxSec {
		dur = m.MaxSec
	}

	var in map[string]any
	switch m.Mapper {
	case "musicgen":
		in = map[string]any{
			"prompt":        req.Prompt,
			"duration":      int(dur),
			"output_format": "wav",
		}
	case "acestep":
		in = map[string]any{
			"prompt":   req.Prompt, // ACE-Step treats this as style tags
			"lyrics":   req.Lyrics,
			"duration": dur,
		}
	default:
		in = map[string]any{
			"prompt":   req.Prompt,
			"duration": dur,
		}
	}

	if req.Seed != nil {
		in["seed"] = *req.Seed
	}
	// Caller-supplied Extra wins, so power users can reach model-specific knobs
	// without waiting for a mapper update.
	for k, v := range req.Extra {
		in[k] = v
	}
	return in
}

type predictionResp struct {
	ID     string `json:"id"`
	Status string `json:"status"`
	Error  any    `json:"error"`
	Output any    `json:"output"`
	URLs   struct {
		Get    string `json:"get"`
		Cancel string `json:"cancel"`
	} `json:"urls"`
	Metrics struct {
		PredictTime float64 `json:"predict_time"`
	} `json:"metrics"`
}

func (r *Replicate) Generate(ctx context.Context, req Request, onProgress func(Progress)) (*Result, error) {
	if !r.Configured() {
		return nil, ErrNotConfigured
	}
	m, ok := r.lookup(req.Model)
	if !ok {
		return nil, fmt.Errorf("unknown model %q for provider replicate", req.Model)
	}

	// Two creation endpoints: a pinned version hash goes to /predictions, an
	// unpinned slug goes to the model's own endpoint and uses its latest version.
	var url string
	body := map[string]any{"input": buildInput(m, req)}
	if m.Ver != "" {
		url = replicateAPI + "/predictions"
		body["version"] = m.Ver
	} else {
		url = fmt.Sprintf("%s/models/%s/predictions", replicateAPI, m.Slug)
	}

	onProgress(Progress{Percent: 5, Message: "submitting to replicate"})
	pred, err := r.do(ctx, http.MethodPost, url, "submitting", body)
	if err != nil {
		return nil, err
	}

	pollURL := pred.URLs.Get
	if pollURL == "" {
		pollURL = replicateAPI + "/predictions/" + pred.ID
	}

	// Replicate gives no real progress signal, so we report coarse state changes
	// and creep the bar toward 90% so a long run does not look frozen.
	pct := 10.0
	ticker := time.NewTicker(2 * time.Second)
	defer ticker.Stop()

	for {
		switch pred.Status {
		case "succeeded":
			onProgress(Progress{Percent: 92, Message: "downloading audio"})
			res, err := r.download(ctx, pred.Output, req.DurationSec)
			if err != nil {
				return nil, err
			}
			// Provenance we can state with certainty. Replicate does not report
			// the seed it used, which is exactly why Lyra mints one itself.
			res.Meta["provider"] = "replicate"
			res.Meta["predictionId"] = pred.ID
			res.Meta["modelSlug"] = m.Slug
			if m.Ver != "" {
				res.Meta["modelVersion"] = m.Ver
			}
			if req.Seed != nil {
				res.Meta["requestedSeed"] = *req.Seed
			}
			if pred.Metrics.PredictTime > 0 {
				// The billed quantity is time on hardware, so this is the honest
				// input to any cost figure — not the list price alone.
				res.Meta["predictTimeSec"] = pred.Metrics.PredictTime
			}
			return res, nil
		case "failed", "canceled":
			return nil, &APIError{
				Provider: "replicate",
				Phase:    "generating",
				Raw:      fmt.Sprintf("prediction %s: %v", pred.Status, pred.Error),
				Code:     codeFromMessage(fmt.Sprint(pred.Error)),
			}
		}

		select {
		case <-ctx.Done():
			// Best effort: stop paying for work nobody is waiting on.
			if pred.URLs.Cancel != "" {
				cctx, cancel := context.WithTimeout(context.WithoutCancel(ctx), 5*time.Second)
				_, _ = r.do(cctx, http.MethodPost, pred.URLs.Cancel, "cancelling", nil)
				cancel()
			}
			return nil, ctx.Err()
		case <-ticker.C:
		}

		if pct < 90 {
			pct += 3
		}
		onProgress(Progress{Percent: pct, Message: pred.Status})

		pred, err = r.do(ctx, http.MethodGet, pollURL, "polling", nil)
		if err != nil {
			return nil, err
		}
	}
}

func (r *Replicate) do(ctx context.Context, method, url, phase string, body any) (*predictionResp, error) {
	var rdr io.Reader
	if body != nil {
		b, err := json.Marshal(body)
		if err != nil {
			return nil, err
		}
		rdr = bytes.NewReader(b)
	}
	httpReq, err := http.NewRequestWithContext(ctx, method, url, rdr)
	if err != nil {
		return nil, err
	}
	httpReq.Header.Set("Authorization", "Bearer "+r.Token)
	httpReq.Header.Set("Content-Type", "application/json")

	resp, err := r.Client.Do(httpReq)
	if err != nil {
		return nil, err
	}
	defer resp.Body.Close()

	raw, err := io.ReadAll(io.LimitReader(resp.Body, 1<<20))
	if err != nil {
		return nil, err
	}
	if resp.StatusCode >= 300 {
		return nil, &APIError{
			Provider: "replicate",
			Status:   resp.StatusCode,
			Code:     extractCode(raw),
			Raw:      strings.TrimSpace(string(raw)),
			Phase:    phase,
		}
	}

	var pred predictionResp
	if err := json.Unmarshal(raw, &pred); err != nil {
		return nil, fmt.Errorf("decode replicate response: %w", err)
	}
	return &pred, nil
}

// download resolves a prediction output to bytes. Output is a URL string for
// single-file models and an array of URLs for models that return several takes.
//
// Result carries one stream, so a multi-output model forces a choice. We take
// the FIRST url — conventionally the primary take — and record the rest in Meta
// rather than dropping them on the floor. This used to take the last element
// and say nothing, which quietly discarded every other output.
func (r *Replicate) download(ctx context.Context, output any, durationSec float64) (*Result, error) {
	var url string
	meta := map[string]any{}

	switch v := output.(type) {
	case string:
		url = v
	case []any:
		if len(v) == 0 {
			return nil, fmt.Errorf("replicate returned an empty output array")
		}
		urls := make([]string, 0, len(v))
		for _, item := range v {
			if s, ok := item.(string); ok {
				urls = append(urls, s)
			}
		}
		if len(urls) == 0 {
			return nil, fmt.Errorf("replicate output array contained no URLs")
		}
		url = urls[0]
		if len(urls) > 1 {
			// Not an error, but the operator should be able to find out that the
			// model offered more than we kept.
			meta["outputCount"] = len(urls)
			meta["unusedOutputs"] = urls[1:]
		}
	default:
		return nil, fmt.Errorf("unexpected replicate output type %T", output)
	}

	req, err := http.NewRequestWithContext(ctx, http.MethodGet, url, nil)
	if err != nil {
		return nil, err
	}
	// No timeout: generated audio can be tens of megabytes.
	resp, err := (&http.Client{}).Do(req)
	if err != nil {
		return nil, err
	}
	if resp.StatusCode >= 300 {
		resp.Body.Close()
		return nil, fmt.Errorf("download %s: %s", url, resp.Status)
	}

	ext := strings.TrimPrefix(path.Ext(path.Base(url)), ".")
	if ext == "" || len(ext) > 5 {
		ext = "wav"
	}
	ct := resp.Header.Get("Content-Type")
	if ct == "" {
		ct = "audio/" + ext
	}

	meta["sourceUrl"] = url

	return &Result{
		Audio: resp.Body, ContentType: ct, Ext: ext,
		DurationSec: durationSec, Meta: meta,
	}, nil
}

// Validate checks the token against the provider rather than waiting for the
// first generation to fail. It distinguishes "your key is wrong" from "this
// machine cannot reach the internet", which are the same symptom otherwise.
func (r *Replicate) Validate(ctx context.Context) error {
	if !r.Configured() {
		return ErrNotConfigured
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, replicateAPI+"/account", nil)
	if err != nil {
		return err
	}
	req.Header.Set("Authorization", "Bearer "+r.Token)

	resp, err := r.Client.Do(req)
	if err != nil {
		// A transport error is not an authentication verdict, and must not be
		// reported as one.
		return fmt.Errorf("could not reach replicate: %w", err)
	}
	defer resp.Body.Close()

	if resp.StatusCode >= 300 {
		raw, _ := io.ReadAll(io.LimitReader(resp.Body, 1<<16))
		return &APIError{
			Provider: "replicate", Status: resp.StatusCode, Phase: "checking the key",
			Raw: strings.TrimSpace(string(raw)),
		}
	}
	return nil
}

// extractCode pulls a provider error code out of a JSON error body. Replicate
// does not always send one, which is why Hint falls back to the status.
func extractCode(raw []byte) string {
	var body struct {
		Code   string `json:"code"`
		Detail string `json:"detail"`
		Title  string `json:"title"`
	}
	if err := json.Unmarshal(raw, &body); err != nil {
		return ""
	}
	if body.Code != "" {
		return body.Code
	}
	return codeFromMessage(body.Detail + " " + body.Title)
}

// codeFromMessage recovers a code that was only mentioned in prose, which is
// how prediction failures usually arrive.
func codeFromMessage(msg string) string {
	for _, code := range []string{"E1001", "E6716", "E8367", "E8765"} {
		if strings.Contains(msg, code) {
			return code
		}
	}
	return ""
}
