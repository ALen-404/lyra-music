# Styles

The palette of clickable phrases under the prompt on Create. One file per group;
each is a heading and its chips.

```json
{
  "id": "genre",
  "label": "Genre",
  "order": 1,
  "styles": [
    { "label": "Lo-fi hip hop" },
    { "label": "1980s", "phrase": "1980s production, gated reverb, chorused" }
  ]
}
```

`label` is what the chip says. `phrase` is what joins the prompt, and is only
needed when the two differ — "1980s" is a good chip and a poor prompt.

Loaded from `LYRA_STYLES_DIR` at boot, so adding a genre is a pull request with
no Go in it. A malformed file is skipped and logged rather than fatal: one bad
contribution must not stop the API from starting.

Nothing here is model-specific by design. If your model responds to a
vocabulary these files do not have, add a file — that is the whole point of it
being a directory.
