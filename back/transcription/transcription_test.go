package transcription

import "testing"

func TestLanguage(t *testing.T) {
	for locale, expected := range map[string]string{"pt-BR": "pt", "EN_us": "en", "por": "", "": ""} {
		if got := Language(locale); got != expected {
			t.Errorf("%q: %q", locale, got)
		}
	}
	if !Audible(" Audio/ogg") || Audible("video/mp4") {
		t.Error("audio types")
	}
}
