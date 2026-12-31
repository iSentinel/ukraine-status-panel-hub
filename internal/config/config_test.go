package config

import (
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestGoodFile(t *testing.T) {
	panels, err := parse([]byte("\xef\xbb\xbf" + `{"panels":[
		{"name":"Кухня","host":"192.168.1.50"},
		{"name":"Office","host":"usp-pro.local:8080","user":"me"}]}`))
	if err != nil {
		t.Fatal(err)
	}
	if len(panels) != 2 || panels[0].User != "admin" || panels[1].User != "me" {
		t.Fatalf("wrong panels: %+v", panels)
	}
}

func TestWrongFiles(t *testing.T) {
	long := strings.Repeat("a", maxNameChars+1)
	many := strings.Repeat(`{"name":"a","host":"b"},`, maxPanels) + `{"name":"a","host":"b"}`
	for name, text := range map[string]string{
		"not JSON":        `panels`,
		"no panels":       `{"panels":[]}`,
		"too many":        `{"panels":[` + many + `]}`,
		"password inside": `{"panels":[{"name":"a","host":"b","password":"c"}]}`,
		"address as link": `{"panels":[{"name":"a","host":"http://b"}]}`,
		"address + path":  `{"panels":[{"name":"a","host":"b/api"}]}`,
		"wrong port":      `{"panels":[{"name":"a","host":"b:70000"}]}`,
		"no name":         `{"panels":[{"name":" ","host":"b"}]}`,
		"long name":       `{"panels":[{"name":"` + long + `","host":"b"}]}`,
		"line break":      `{"panels":[{"name":"a\nb","host":"b"}]}`,
		"quote in user":   `{"panels":[{"name":"a","host":"b","user":"x\"y"}]}`,
		"same name twice": `{"panels":[{"name":"a","host":"b"},{"name":"A","host":"c"}]}`,
		"extra text":      `{"panels":[{"name":"a","host":"b"}]} {}`,
	} {
		if _, err := parse([]byte(text)); err == nil {
			t.Errorf("%s: the file was taken", name)
		}
	}
}

func TestSameAddressTwice(t *testing.T) {
	const list = `{"panels":[{"name":"a","host":"%s"},{"name":"b","host":"%s"}]}`
	for _, test := range []struct {
		first, second string
		allowed       bool
	}{
		{"192.168.1.5", "192.168.1.5", false},
		{"192.168.1.5", "192.168.1.5:80", false},
		{"usp.local", "USP.Local.", false},
		{"usp.local:8080", "usp.local:08080", false},
		{"192.168.1.5", "192.168.1.5:8080", true},
		{"192.168.1.5", "192.168.1.6", true},
	} {
		_, err := parse(fmt.Appendf(nil, list, test.first, test.second))
		if (err == nil) != test.allowed {
			t.Errorf("%s and %s: %v", test.first, test.second, err)
		}
	}
}

func TestLoad(t *testing.T) {
	if _, err := Load("../../panels.example.json"); err != nil {
		t.Errorf("the example file is wrong: %v", err)
	}
	if _, err := Load("no-such-file.json"); err == nil {
		t.Error("a missing file was taken")
	}
	path := filepath.Join(t.TempDir(), "large.json")
	if err := os.WriteFile(path, make([]byte, maxFileBytes+1), 0o600); err != nil {
		t.Fatal(err)
	}
	if _, err := Load(path); err == nil || !strings.Contains(err.Error(), "larger") {
		t.Errorf("a file that is too large: %v", err)
	}
}
