package config

import "testing"

func TestRules(t *testing.T) {
	const start = `{"panels":[{"name":"a","host":"1.2.3.4"}],"sources":{"ups":{"type":"values"}},"notify":{"ntfy":true},"rules":[`
	for text, isGood := range map[string]bool{
		`{"source":"ups","item":"Charge","below":30,"panels":["a"]}`:             true,
		`{"source":"ups","item":"Charge","below":0,"phone":true,"text":"Мало"}`:  true,
		`{"source":"ups","item":"State","is":"on","panels":["a"],"phone":true}`:  true,
		`{"source":"pve","item":"Charge","below":30,"panels":["a"]}`:             false,
		`{"source":"ups","item":" ","below":30,"panels":["a"]}`:                  false,
		`{"source":"ups","item":"Charge","panels":["a"]}`:                        false,
		`{"source":"ups","item":"Charge","below":30,"above":80,"panels":["a"]}`:  false,
		`{"source":"ups","item":"Charge","below":30}`:                            false,
		`{"source":"ups","item":"Charge","below":30,"panels":["b"]}`:             false,
		`{"source":"ups","item":"Charge","below":30,"phone":true,"text":"a\nb"}`: false,
	} {
		if _, err := Parse([]byte(start + text + `]}`)); (err == nil) != isGood {
			t.Errorf("%s: %v", text, err)
		}
	}
}

// TestRuleNamesTheEntity: two entities can have the same name on the screen.
func TestRuleNamesTheEntity(t *testing.T) {
	for item, isGood := range map[string]bool{"sensor.room": true, "Room": false, "sensor.other": false} {
		text := `{"panels":[{"name":"a","host":"1.2.3.4"}],"sources":{"home":{"type":"homeassistant","url":"http://192.168.1.5:8123",
			"entities":[{"id":"sensor.room","name":"Room"}]}},"rules":[{"source":"home","item":"` + item + `","below":5,"panels":["a"]}]}`
		if _, err := Parse([]byte(text)); (err == nil) != isGood {
			t.Errorf("%s: %v", item, err)
		}
	}
}

func TestPhoneNeedsNotify(t *testing.T) {
	const text = `{"panels":[{"name":"a","host":"1.2.3.4"}],"sources":{"ups":{"type":"values"}},"notify":{},
		"rules":[{"source":"ups","item":"Charge","below":30,"phone":true}]}`
	if _, err := Parse([]byte(text)); err == nil {
		t.Error("the message would go nowhere")
	}
}

func TestFits(t *testing.T) {
	limit := 30.0
	below, above, is := Rule{Below: &limit}, Rule{Above: &limit}, Rule{Is: "on"}
	for _, test := range []struct {
		rule          Rule
		value         any
		fits, isKnown bool
	}{
		{below, 29.9, true, true}, {below, 30.0, false, true}, {above, 30.1, true, true}, {above, 30.0, false, true},
		{below, nil, false, false}, {below, "low", false, false},
		{is, "ON", true, true}, {is, "off", false, true}, {is, 1.0, false, false},
	} {
		if fits, isKnown := test.rule.Fits(test.value); fits != test.fits || isKnown != test.isKnown {
			t.Errorf("%+v: %v, %v", test, fits, isKnown)
		}
	}
}
