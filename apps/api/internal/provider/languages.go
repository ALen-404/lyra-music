package provider

import "strings"

/*
 * The languages a vocal can be asked for.
 *
 * Checked here rather than upstream, because upstream does not check: the value
 * is tokenised into the model's metadata header verbatim, so "english" or "EN "
 * or a typo does not fail — it poisons the header quietly and the take comes
 * back sung in whatever the model guessed. A control that silently does nothing
 * is the failure this codebase keeps finding, and a list is cheap.
 *
 * Copied from ACE-Step's constants.VALID_LANGUAGES. "unknown" is in the list on
 * purpose: it is what an instrumental sends, and it is a legitimate way to say
 * "you decide".
 */
var vocalLanguages = map[string]bool{
	"ar": true, "az": true, "bg": true, "bn": true, "ca": true,
	"cs": true, "da": true, "de": true, "el": true, "en": true,
	"es": true, "fa": true, "fi": true, "fr": true, "he": true,
	"hi": true, "hr": true, "ht": true, "hu": true, "id": true,
	"is": true, "it": true, "ja": true, "ko": true, "la": true,
	"lt": true, "ms": true, "ne": true, "nl": true, "no": true,
	"pa": true, "pl": true, "pt": true, "ro": true, "ru": true,
	"sa": true, "sk": true, "sr": true, "sv": true, "sw": true,
	"ta": true, "te": true, "th": true, "tl": true, "tr": true,
	"uk": true, "ur": true, "vi": true,
	// Separate entries upstream, and separate languages: yue is Cantonese,
	// zh is Mandarin. Collapsing them would sing the wrong one.
	"yue": true, "zh": true,
	"unknown": true,
}

// ValidVocalLanguage reports whether a code is one the model was trained on.
// Empty is valid and means "leave it to the model".
func ValidVocalLanguage(code string) bool {
	if code == "" {
		return true
	}
	return vocalLanguages[strings.ToLower(strings.TrimSpace(code))]
}
