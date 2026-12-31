package config

import (
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestGoodFile(t *testing.T) {
	file, err := Parse([]byte("\xef\xbb\xbf" + `{"panels":[
		{"name":"Кухня","host":"192.168.1.50"},
		{"name":"Office","host":"usp-pro.local:8080","user":"me"}]}`))
	if err != nil {
		t.Fatal(err)
	}
	panels := file.Panels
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
		if _, err := Parse([]byte(text)); err == nil {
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
		_, err := Parse(fmt.Appendf(nil, list, test.first, test.second))
		if (err == nil) != test.allowed {
			t.Errorf("%s and %s: %v", test.first, test.second, err)
		}
	}
}

func TestSources(t *testing.T) {
	const file = `{"panels":[{"name":"a","host":"b"}],%s}`
	good := `"language":"en","show":{"a":["ups","own"]},"sources":{
		"ups":{"type":"nut","address":"127.0.0.1:3493","ups":"ups"},
		"pve":{"type":"proxmox","url":"https://10.0.0.1:8006/"},"own":{"type":"values"}}`
	read, err := Parse(fmt.Appendf(nil, file, good))
	if err != nil {
		t.Fatal(err)
	}
	if read.Sources["ups"].Title != "UPS" || read.Sources["pve"].URL != "https://10.0.0.1:8006" {
		t.Errorf("wrong sources: %+v", read.Sources)
	}
	for name, text := range map[string]string{
		"language":       `"language":"de"`,
		"type":           `"sources":{"a":{"type":"x"}}`,
		"name":           `"sources":{"A b":{"type":"values"}}`,
		"no address":     `"sources":{"a":{"type":"nut","ups":"ups"}}`,
		"command in UPS": `"sources":{"a":{"type":"nut","address":"b:1","ups":"a\nFSD b"}}`,
		"not encrypted":  `"sources":{"a":{"type":"proxmox","url":"http://b:8006"}}`,
		"token inside":   `"sources":{"a":{"type":"proxmox","url":"https://b:8006","token":"c"}}`,
		"long title":     `"sources":{"a":{"type":"values","title":"` + strings.Repeat("a", 33) + `"}}`,
		"unknown panel":  `"show":{"b":[]}`,
		"unknown source": `"show":{"a":["x"]}`,
	} {
		if _, err := Parse(fmt.Appendf(nil, file, text)); err == nil {
			t.Errorf("%s: the file was taken", name)
		}
	}
}

func TestCalendars(t *testing.T) {
	const file = `{"panels":[{"name":"a","host":"b"}],%s}`
	read, err := Parse(fmt.Appendf(nil, file, `"calendars":{"my-work":{"panels":["a"]},"x":{"panels":["a"],"remind":-1}}`))
	if err != nil {
		t.Fatal(err)
	}
	if read.Timezone != "Europe/Kyiv" || *read.Calendars["my-work"].Remind != 30 || *read.Calendars["x"].Remind != -1 {
		t.Errorf("wrong calendars: %+v", read)
	}
	if LinkVariable("my-work") != "USP_HUB_CALENDAR_MY_WORK" {
		t.Error(LinkVariable("my-work"))
	}
	for name, text := range map[string]string{
		"time zone":     `"timezone":"Kyiv"`,
		"name":          `"calendars":{"A":{"panels":["a"]}}`,
		"no panel":      `"calendars":{"a":{}}`,
		"unknown panel": `"calendars":{"a":{"panels":["b"]}}`,
		"long reminder": `"calendars":{"a":{"panels":["a"],"remind":10081}}`,
		"group alone":   `"groups":[{"main":"a","others":[]}]`,
		"group, no one": `"groups":[{"main":"a","others":["b"]}]`,
		"panel twice":   `"groups":[{"main":"a","others":["a"]}]`,
		"link inside":   `"calendars":{"a":{"panels":["a"],"link":"https://b"}}`,
	} {
		if _, err := Parse(fmt.Appendf(nil, file, text)); err == nil {
			t.Errorf("%s: the file was taken", name)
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

func TestGroups(t *testing.T) {
	const panels = `{"panels":[{"name":"a","host":"x"},{"name":"b","host":"y"},{"name":"c","host":"z"}]`
	alone, err := Parse([]byte(panels + "}"))
	if err != nil || len(alone.Groups) != 0 {
		t.Errorf("without groups every panel works on its own: %+v, %v", alone.Groups, err)
	}
	read, err := Parse([]byte(panels + `,"groups":[{"main":"a","others":["b","c"]}]}`))
	if err != nil || len(read.Groups) != 1 || read.Groups[0].Screens {
		t.Errorf("wrong groups: %+v, %v", read.Groups, err)
	}
	if _, err = Parse([]byte(panels + `,"groups":[{"main":"a","others":["b"]},{"main":"c","others":["b"]}]}`)); err == nil {
		t.Error("a panel cannot follow two others")
	}
}
