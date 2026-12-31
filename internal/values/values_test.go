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

// shown asks the board for the next source of the panel.
func shown(b *Board, seconds int) string {
	name, _ := b.Next("Kitchen", start.Add(time.Duration(seconds)*time.Second))
	return name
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
	if name, _ := b.Next("Office", start); name != "" {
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
	_, body := b.Next("Kitchen", start.Add(100*time.Second))
	var sent Screen
	if err := json.Unmarshal(body, &sent); err != nil || sent.TTL != 80 {
		t.Errorf("the panel must get the time that is left: %s", body)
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
