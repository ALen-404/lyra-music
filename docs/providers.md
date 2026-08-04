# Writing a provider

A provider is a source of generated audio. Adding one is the main way to extend
Lyra, and it is deliberately the only thing you need to touch: implement four
methods, register the type, and the model appears in the UI, the queue, the
progress stream, and the API without further changes.

This is the extension point the project is organised around — see
[ADR 0004](adr/0004-provider-is-the-core-abstraction.md) for why.

## The interface

From [`internal/provider/provider.go`](../apps/api/internal/provider/provider.go):

```go
type Provider interface {
	// Name is the stable identifier persisted on every generation row.
	// Changing it orphans existing rows, so choose once.
	Name() string

	// Configured reports whether the credentials or endpoint this provider
	// needs are present. Unconfigured providers stay registered but are
	// hidden from the catalogue.
	Configured() bool

	// Models lists what this provider can generate.
	Models() []Model

	// Generate blocks until the audio is ready or ctx is cancelled.
	// onProgress may be called any number of times, including zero.
	Generate(ctx context.Context, req Request, onProgress func(Progress)) (*Result, error)
}
```

The types you exchange:

```go
type Request struct {
	Prompt      string
	Lyrics      string
	DurationSec float64
	Model       string          // the Model.ID the user picked
	Seed        *int64
	Extra       map[string]any  // caller-supplied escape hatch
}

type Result struct {
	Audio       io.ReadCloser   // the caller closes it
	ContentType string
	Ext         string          // no leading dot: "wav", "mp3"
	DurationSec float64
}

type Model struct {
	ID             string   // stable; persisted on the generation row
	Label          string   // shown in the dropdown
	Description    string   // one line, shown under the dropdown
	MaxSec         float64
	SupportsLyrics bool     // controls whether the lyrics field appears
}
```

`Request` is a lowest common denominator on purpose. Anything only your backend
understands should arrive through `Extra` rather than becoming a field, because
a new field is a change every provider has to think about.

## A worked example

The shape below is the one both existing providers follow: submit, poll,
download. It is written against a local ACE-Step server, which is the next
provider we intend to add.

```go
type ACEStep struct {
	BaseURL string // e.g. http://127.0.0.1:8001
	Token   string // optional; ACESTEP_API_KEY
	Client  *http.Client
}

func (a *ACEStep) Name() string     { return "acestep" }
func (a *ACEStep) Configured() bool { return a.BaseURL != "" }

func (a *ACEStep) Models() []Model {
	// Prefer asking the server over hardcoding: ACE-Step exposes GET /v1/models,
	// so the catalogue can reflect what is actually loaded on this machine.
	return []Model{{
		ID: "acestep-v15-turbo", Label: "ACE-Step 1.5 turbo (local)",
		Description: "Runs on your own machine. No API cost.",
		MaxSec:      240, SupportsLyrics: true,
	}}
}

func (a *ACEStep) Generate(ctx context.Context, req Request, onProgress func(Progress)) (*Result, error) {
	if !a.Configured() {
		return nil, ErrNotConfigured
	}

	onProgress(Progress{Percent: 5, Message: "submitting"})
	taskID, err := a.submit(ctx, req)
	if err != nil {
		return nil, err
	}

	ticker := time.NewTicker(2 * time.Second)
	defer ticker.Stop()

	for {
		select {
		case <-ctx.Done():
			return nil, ctx.Err() // cancel the upstream job too, if you can
		case <-ticker.C:
		}

		state, err := a.poll(ctx, taskID)
		if err != nil {
			return nil, err
		}
		switch state.Status {
		case statusSucceeded:
			onProgress(Progress{Percent: 92, Message: "downloading"})
			return a.download(ctx, state.File, req.DurationSec)
		case statusFailed:
			return nil, fmt.Errorf("acestep task %s failed: %s", taskID, state.Error)
		}
		onProgress(Progress{Percent: state.Percent, Message: state.Status})
	}
}
```

Register it in [`cmd/lyra-api/main.go`](../apps/api/cmd/lyra-api/main.go):

```go
registry := provider.NewRegistry(
	provider.NewReplicate(cfg.ReplicateToken, cfg.ReplicateModels),
	provider.NewACEStep(cfg.ACEStepURL, cfg.ACEStepToken),
	provider.NewMock(),
)
```

**Order matters.** The frontend defaults to the first entry in the catalogue, so
put real providers before the offline mock.

## Rules that are easy to get wrong

**Return an error rather than silence.** A provider that returns an empty or
silent file looks to the user like a Lyra bug. If the upstream response is not
what you expected, say so with its own text in the message — never replace it
with a generic string.

**Never swallow the upstream error.** The user can read it. Wrap it with
context, do not discard it.

**Honour `ctx`.** Cancellation means the user closed the tab or the process is
shutting down. Stop polling, and cancel the upstream job if the API allows it —
on a metered provider, an abandoned job is money.

**Progress is best-effort.** Most hosted APIs report nothing useful. Move the
bar on state transitions and creep it while polling so a long run does not look
frozen. The worker throttles writes, so calling `onProgress` often is fine.

**Clamp to `MaxSec` yourself.** The API clamps to a global ceiling, but only the
provider knows its own model's limit.

**Do not put a timeout on the download.** Generated audio can be tens of
megabytes. Use a timeout for control-plane calls and none for the byte stream.

**Prefer asking the server for its catalogue.** Hardcoded model lists go stale.
If the backend can enumerate its models, use that and keep the static list as a
fallback.

**Read the code that consumes a value, not the table that declares it.** This
is now the third time a backend's own prose has been wrong about its own
behaviour, and each time it cost a shipped feature that quietly did nothing:

| what a document said | what the executable code said |
| --- | --- |
| `seed` sets the seed | only when `use_random_seed` is false, which defaults true — every take recorded a seed the model never used |
| `repaint_strength` counts down from the source | `injection_ratio = 1 - strength` counts up; the Gradio slider and the request model agree, one stale comment does not |
| `complete` is "audio continuation" | it is instrument fill. No padding branch, the caller's duration discarded when source audio is present, and an instruction template naming instruments. Every "make it longer" came back the same length, rearranged |

A schema tells you a field is accepted. A parameter table tells you what someone
meant. Only the consuming code tells you what happens, and where they disagree
it is the code that runs.

## Optional capabilities

Two interfaces a provider may implement. Both are optional and checked by type
assertion, so not implementing one is different from failing it:

```go
// Checked by GET /api/providers/{name}/check, so a bad key surfaces
// immediately instead of as a failed generation a minute later.
type Validator interface {
	Validate(ctx context.Context) error
}
```

Declare `Model.Tasks` for verbs beyond plain generation — `extend`, `repaint`,
`cover`. A task that acts on audio arrives with `Request.Source`, a lazy opener
so a provider that ignores it never pays to open it. **Only declare what you
have confirmed works**: the UI hides verbs a model does not advertise, and a
button that cannot work is worse than an absent one.

### Never store what you cannot check

A provider records facts about a run that Lyra then presents as true. Two rules
follow, both learned the hard way:

- **A capability is not real because a document says so.** ACE-Step's client
  declared extend, repaint and cover for a release while never uploading the
  source audio, and stored the results as derivations of takes the server had
  never seen.
- **When the server reports something you also asked for, compare them.**
  ACE-Step returns `seed_value`, the seed it actually used. Lyra sends a seed
  and records that same field — and for a release the two were never compared,
  while `use_random_seed` defaulted to true and made the sent seed a no-op. The
  evidence that the record was wrong was already in the row.

So a provider that both asks for something and is told what happened should
fail the take when they disagree, rather than storing the request and hoping.
`ACEStep.download` is the worked example.

**A provider that declares one of these must consume `Request.Source`**, and
must return an error if it cannot. Ignoring the opener does not fail — the model
generates from the prompt alone and returns audio of about the right length, so
the assertions pass and Lyra stores the result with `task='repaint'` and a
`source_id` pointing at a take whose bytes were never sent. That is a fabricated
record, which is the one failure this project cannot absorb. The ACE-Step
provider did exactly this until it was made to refuse; only the offline mock
consumes the source today.

Set `Model.CostPerRunUSD` when a published price exists. Leave it nil when it
does not — the UI says "cost unknown" rather than showing a nil as zero, and a
wrong number is worse than an absent one. Zero means genuinely free, as the
offline provider is.

Errors should be `*provider.APIError`, which carries the status, the provider's
own code, the phase, and the untruncated upstream body. `provider.Hint` turns
that into one actionable sentence; add a case there when a provider has codes
worth naming.

## Testing without spending money

`internal/provider/mock.go` synthesises a chord locally: no key, no network, no
cost. It exists so the queue, progress stream, and storage path can be exercised
end to end, in tests and in a first run.

Use it as the reference for the contract — it is the shortest complete
implementation in the tree.

## Reporting what you actually did

`Result.Meta` is a free-form map persisted verbatim on the generation row. Put
in it anything the backend reveals about the run that the request did not
already say:

```go
res.Meta = map[string]any{
	"provider":     "acestep",
	"seedUsed":     state.SeedValue,      // if the backend reports its own
	"resolvedPrompt": state.Prompt,       // if a planner rewrote it
	"detectedBPM":  state.Metas.BPM,      // if it analysed the output
	"modelVersion": state.DiTModel,
}
```

This is not decoration. Lyra sits at the only layer that sees the complete
picture of a run, and this map is where that picture is kept — it is the point
of the product. ACE-Step's `/query_result`, for instance, returns the seed it
used, the prompt its planner rewrote, and detected tempo, key, and time
signature on **every** call, and no other frontend in that ecosystem stores any
of it.

`Request.Seed` is always populated: Lyra mints one at insert time and persists
it before dispatch, so it is known even when the backend will not tell you which
seed it used. Send it if your API accepts one. If the API's seed field is a list
or has a different name, map it in `buildInput` rather than ignoring it.
