package config

import "testing"

func TestHomeAssistant(t *testing.T) {
	const start = `{"panels":[{"name":"a","host":"1.2.3.4"}],"sources":{"home":{"type":"homeassistant",`
	const room = `"entities":[{"id":"sensor.room"}]`
	for text, isGood := range map[string]bool{
		`"url":"http://192.168.1.5:8123/",` + room:                                          true,
		`"url":"http://homeassistant.local:8123",` + room:                                   true,
		`"url":"https://ha.example.com",` + room:                                            true,
		`"url":"http://ha.example.com",` + room:                                             false, // the token would go without encryption
		`"url":"http://8.8.8.8:8123",` + room:                                               false,
		`"url":"https://ha.example.com/api",` + room:                                        false,
		`"url":"https://u:p@ha.example.com",` + room:                                        false,
		`"url":"http://192.168.1.5:8123","entities":[]`:                                     false,
		`"url":"http://192.168.1.5:8123","entities":[{"id":"../config"}]`:                   false,
		`"url":"http://192.168.1.5:8123","entities":[{"id":"a.b"},{"id":"a.b","name":"x"}]`: false,
	} {
		if _, err := Parse([]byte(start + text + `}}}`)); (err == nil) != isGood {
			t.Errorf("%s: %v", text, err)
		}
	}
}
