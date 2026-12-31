package copies

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"strings"
)

// The reasons why an answer is not saved.
var (
	ErrNotSettings = errors.New("the answer does not hold the whole settings of a panel")
	ErrSecret      = errors.New("the answer holds a password or a key")
)

// needed are the fields that every USP Mini since 0.5.4 sends, each with an
// example of its type. A dot leads into an object.
var needed = map[string]any{
	"hostname": "", "wifi": []any{}, "staSsid": "", "apSsid": "", "mode": "",
	"brightness": json.Number(""), "rotation": json.Number(""),
	"clock.tz": "", "clock.lang": "", "clock.miniScreens": json.Number(""),
	"clock.miniRotateSec": json.Number(""), "clock.miniAlertRegion": json.Number(""),
	"display": map[string]any{}, "auth.passSet": false,
}

// secretEndings are the ends of the names of secret fields: pass, staPass,
// apPass, key. The others are for firmware that is still to come. Names such
// as passSet and keySet only say that there is a secret.
var secretEndings = []string{"pass", "password", "passwd", "key", "token", "secret"}

// harmlessKey ends like a secret, but is the number of a district.
const harmlessKey = "clock.miniDistrict.key"

// clean checks the settings that a panel sent and writes them anew. So the
// file holds only what was checked, also when a field came twice.
func clean(text []byte) ([]byte, error) {
	if !json.Valid(text) {
		return nil, ErrNotSettings
	}
	var settings map[string]any
	decoder := json.NewDecoder(bytes.NewReader(text))
	decoder.UseNumber() // numbers stay as they are written
	if decoder.Decode(&settings) != nil || settings["mode"] != "mini" {
		return nil, ErrNotSettings
	}
	for path, example := range needed {
		if value := find(settings, path); fmt.Sprintf("%T", value) != fmt.Sprintf("%T", example) {
			return nil, fmt.Errorf("%w: %s", ErrNotSettings, path)
		}
	}
	if path := findSecret(settings, ""); path != "" {
		return nil, fmt.Errorf("%w: %s", ErrSecret, path)
	}
	var out bytes.Buffer
	encoder := json.NewEncoder(&out)
	encoder.SetEscapeHTML(false)
	err := encoder.Encode(settings)
	return out.Bytes(), err
}

// find gives the value of a field, or nil.
func find(settings map[string]any, path string) any {
	name, rest, isDeeper := strings.Cut(path, ".")
	if !isDeeper {
		return settings[name]
	}
	inside, _ := settings[name].(map[string]any)
	return find(inside, rest)
}

// findSecret gives the path of a field with a secret name, or "".
func findSecret(value any, path string) string {
	switch value := value.(type) {
	case map[string]any:
		for name, inside := range value {
			next := strings.TrimPrefix(path+"."+name, ".")
			if isSecret(name) && next != harmlessKey {
				return next
			}
			if found := findSecret(inside, next); found != "" {
				return found
			}
		}
	case []any:
		for _, inside := range value {
			if found := findSecret(inside, path); found != "" {
				return found
			}
		}
	}
	return ""
}

// isSecret looks at the name only: even an empty password shows that the
// answer is not the copy without secrets.
func isSecret(name string) bool {
	name = strings.ToLower(name)
	for _, ending := range secretEndings {
		if strings.HasSuffix(name, ending) {
			return true
		}
	}
	return false
}
