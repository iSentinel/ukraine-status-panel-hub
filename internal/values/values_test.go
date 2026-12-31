package values

import (
	"encoding/json"
	"errors"
	"fmt"
	"strings"
	"testing"
	"time"
)

var start = time.Date(2026, 12, 31, 12, 0, 0, 0, time.UTC)

// simple is a screen with one value that stays fresh for ttl seconds.
func simple(title string, ttl int) Screen {
	return Screen{Title: title, TTL: ttl, Items: []Item{{Name: "a", Value: 1}}}
}

func TestParse(t *testing.T) {
	screen, err := Parse([]byte(`{"title":"UPS","items":[{"name":"<b>","v":null},{"name":"c","v":"on"}]}`))
	if err != nil || screen.TTL != defaultTTL {
		t.Fatalf("%+v, %v", screen, err)
	}
	body, err := screen.encode()
	if err != nil || !strings.Contains(string(body), `{"name":"<b>","v":null}`) {
		t.Errorf("%s, %v", body, err)
	}
	item := `{"name":"a","v":1}`
	for name, text := range map[string]string{
		"not JSON":    `x`,
		"no title":    `{"items":[` + item + `]}`,
		"long title":  `{"title":"` + strings.Repeat("a", maxTitle+1) + `","items":[` + item + `]}`,
		"no items":    `{"title":"a","items":[]}`,
		"five items":  `{"title":"a","items":[` + strings.Repeat(item+",", 4) + item + `]}`,
		"short ttl":   `{"title":"a","ttl":5,"items":[` + item + `]}`,
		"long ttl":    `{"title":"a","ttl":3601,"items":[` + item + `]}`,
		"wrong field": `{"title":"a","itmes":[]}`,
		"value list":  `{"title":"a","items":[{"name":"a","v":[1]}]}`,
		"extra text":  `{"title":"a","items":[` + item + `]}{}`,
		"too long":    `{"title":"a","items":[{"name":"a","v":"` + strings.Repeat("b", MaxBytes) + `"}]}`,
	} {
		if _, err := Parse([]byte(text)); err == nil {
			t.Errorf("%s: taken", name)
		}
	}
}

// TestFieldLimits follows the rules of a panel (src/MiniWidget.h of USP Mini).
func TestFieldLimits(t *testing.T) {
	parse := func(fields, item string) error {
		_, err := Parse(fmt.Appendf(nil, `{"title":"a"%s,"items":[%s]}`, fields, item))
		return err
	}
	const good = `{"name":"a","v":1}`
	long := func(size int) string { return `"` + strings.Repeat("a", size) + `"` }
	for _, fields := range []string{`,"schema":1`, `,"keep":3600,"sec":5`, `,"layout":"new"`, `,"status":` + long(32)} {
		if err := parse(fields, good); err != nil {
			t.Errorf("%s: %v", fields, err)
		}
	}
	for _, fields := range []string{`,"schema":2`, `,"schema":0`, `,"ttl":0`, `,"keep":3601`, `,"keep":-1`,
		`,"sec":4`, `,"sec":0`, `,"sec":301`, `,"layout":1`, `,"status":` + long(33), `,"status":"a\nb"`} {
		if parse(fields, good) == nil {
			t.Errorf("%s: taken", fields)
		}
	}
	for _, item := range []string{`"name":"a","v":null`, `"name":` + long(24) + `,"v":` + long(16) + `,"u":` + long(12),
		`"name":"a","v":-999999999.5,"d":2,"lo":1,"hi":1,"st":"bad"`} {
		if err := parse("", "{"+item+"}"); err != nil {
			t.Errorf("%s: %v", item, err)
		}
	}
	for _, item := range []string{`"name":"a"`, `"v":1`, `"name":"","v":1`, `"name":` + long(25) + `,"v":1`,
		`"name":"a","v":""`, `"name":"a","v":` + long(17), `"name":"a","v":1e9`, `"name":"a","v":true`,
		`"name":"a","v":1,"u":` + long(13), `"name":"a","v":1,"d":3`, `"name":"a","v":1,"d":-1`,
		`"name":"a","v":1,"lo":2,"hi":1`, `"name":"a","v":1,"st":"red"`} {
		if parse("", "{"+item+"}") == nil {
			t.Errorf("%s: taken", item)
		}
	}
}

// shown asks the board for the next source of the panel.
func shown(b *Board, seconds int) string {
	return b.Next("Kitchen", start.Add(time.Duration(seconds)*time.Second)).Source
}

// TestBadValuesKeepTheGoodOnes goes the way of POST /api/values/NAME.
func TestBadValuesKeepTheGoodOnes(t *testing.T) {
	b := NewBoard([]string{"a"}, nil)
	_ = b.Put("a", simple("good", 180), start)
	bad := simple("bad", 180)
	bad.Items[0].Name = ""
	if b.Put("a", bad, start) == nil {
		t.Error("a value without a name was taken")
	}
	if got := b.Snapshot(start)[0].Screen.Title; got != "good" {
		t.Errorf("the page shows %q", got)
	}
}

func TestSourcesTakeTurns(t *testing.T) {
	b := NewBoard([]string{"a", "b", "c", "d"}, map[string][]string{"Kitchen": {"a", "b", "d"}})
	if shown(b, 0) != "" {
		t.Error("there is nothing to show yet")
	}
	for _, name := range []string{"a", "b", "c"} {
		if err := b.Put(name, simple(name, 180), start); err != nil {
			t.Fatal(err)
		}
	}
	got := fmt.Sprint(shown(b, 0), shown(b, 60), shown(b, 120))
	if got != "aba" { // c is not for this panel, d has no values
		t.Errorf("order %q", got)
	}
	if b.Next("Office", start).Source != "" {
		t.Error("a panel that is not named gets nothing")
	}
}

func TestUrgentIsShownAlone(t *testing.T) {
	b := NewBoard([]string{"a", "ups"}, map[string][]string{"Kitchen": {"a", "ups"}})
	battery := simple("ups", 180)
	battery.Urgent = true
	_ = b.Put("a", simple("a", 180), start)
	_ = b.Put("ups", battery, start)
	if got := fmt.Sprint(shown(b, 0), shown(b, 1), shown(b, 2)); got != "upsupsups" {
		t.Errorf("order %q", got)
	}
	battery.Urgent = false
	_ = b.Put("ups", battery, start)
	if got := shown(b, 3); got != "a" {
		t.Errorf("then %q", got)
	}
}

func TestOldValues(t *testing.T) {
	b := NewBoard([]string{"a"}, map[string][]string{"Kitchen": {"a"}})
	_ = b.Put("a", simple("a", 180), start)
	b.Fail("a", errors.New("no answer"))
	turn := b.Next("Kitchen", start.Add(100*time.Second))
	var sent Screen
	if err := json.Unmarshal(turn.Body, &sent); err != nil || sent.TTL != 80 || turn.Fresh != 80*time.Second {
		t.Errorf("the panel must get the time that is left: %s", turn.Body)
	}
	if shown(b, 175) != "" {
		t.Error("values that are too old were sent")
	}
	source := b.Snapshot(start.Add(200 * time.Second))[0]
	if source.Fresh || source.Error != "no answer" || source.Screen == nil {
		t.Errorf("wrong state: %+v", source)
	}
	if err := b.Put("x", simple("x", 180), start); !errors.Is(err, ErrUnknown) {
		t.Errorf("an unknown source: %v", err)
	}
}
