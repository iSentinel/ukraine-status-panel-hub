package config

import (
	"slices"
	"testing"
)

func TestNotify(t *testing.T) {
	const start = `{"panels":[{"name":"a","host":"1.2.3.4"}],"notify":`
	for text, isGood := range map[string]bool{
		`{"telegramChat":"-1001234","ntfy":true}`: true,
		`{"telegramChat":"@my_channel"}`:          true,
		`{"telegramChat":"Olena"}`:                false,
		`{"about":["mains"]}`:                     true,
		`{"about":["alerts"]}`:                    false,
		`{"token":"123:abc"}`:                     false, // a secret does not belong here
	} {
		if _, err := Parse([]byte(start + text + `}`)); (err == nil) != isGood {
			t.Errorf("%s: %v", text, err)
		}
	}
	for text, want := range map[string][]string{`{}`: Abouts, `{"about":[]}`: {}} {
		file, err := Parse([]byte(start + text + `}`))
		if err != nil || !slices.Equal(file.Notify.About, want) {
			t.Errorf("%s: %+v, %v", text, file, err)
		}
	}
}
