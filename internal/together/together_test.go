package together

import (
	"os"
	"reflect"
	"strings"
	"testing"
)

// read takes the common settings from a real export.
func read(t *testing.T, change ...string) Settings {
	t.Helper()
	raw, err := os.ReadFile("../copies/testdata/export.json")
	if err != nil {
		t.Fatal(err)
	}
	settings, err := Read([]byte(strings.NewReplacer(change...).Replace(string(raw))))
	if err != nil {
		t.Fatal(err)
	}
	return settings
}

func TestOwnSettingsStay(t *testing.T) {
	main := read(t)
	for _, name := range []string{"miniSvitlobot", "miniBetaUpdates", "miniHistory", "hostname", "brightness"} {
		if _, isThere := main[name]; isThere {
			t.Errorf("%s belongs to one panel", name)
		}
	}
	if other := read(t, `"brightness":50`, `"brightness":90`, `"usp-mini"`, `"office"`); !main.Same(other) {
		t.Error("the name and the brightness must not count")
	}
}

func TestMissing(t *testing.T) {
	main, other := read(t), read(t, `"miniRotateSec":15`, `"miniRotateSec":20`, `"miniTheme":0,`, "")
	if main.Same(other) {
		t.Error("the settings are different")
	}
	missing := main.Missing(other, nil)
	if got := missing.Names(); !reflect.DeepEqual(got, []string{"miniRotateSec", "miniTheme"}) {
		t.Errorf("missing %v", got)
	}
	body, err := main.Missing(other, []string{"miniTheme"}).Body()
	if err != nil || string(body) != `{"clock":{"miniRotateSec":15}}` {
		t.Errorf("request %s, %v", body, err)
	}
}

func TestOtherDevice(t *testing.T) {
	if _, err := Read([]byte(`{"clock":{}}`)); err == nil {
		t.Error("this is not a panel")
	}
}
