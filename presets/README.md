# Presets

Starting points, as data. Each file is one preset; Lyra loads this directory at
runtime, so adding one is a pull request with no Go in it.

The default preset loads silently, which means the first screen a new user sees
is already filled in and immediately generatable. Nobody should have to learn
the word "preset" to hear a note.

## Fields

| | |
| --- | --- |
| `id` | Stable identifier. Changing it orphans anything referring to it. |
| `label` | Shown in the picker. |
| `description` | One line, shown under the picker. |
| `prompt` | The descriptor list this preset stands for. |
| `lyrics` | Optional starter lyrics. Omit for instrumentals. |
| `durationSec` | Default length. |
| `default` | At most one preset may set this; it is what loads on first paint. |
| `params` | Provider-specific knobs, passed through untouched. |

Only put things in `params` that a provider will actually honour. A knob that
every backend ignores looks like a control and is a lie.

`prompt` is the load-bearing field. Prefer a comma-separated descriptor list —
instrument, texture, tempo feel, mood — over a sentence. Vague prompts produce
generic output and overloaded ones produce incoherent output; these files exist
so a newcomer starts from neither.
