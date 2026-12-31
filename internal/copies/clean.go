package copies

import (
	"bytes"
	_ "embed"
	"encoding/json"
	"errors"
	"fmt"
	"reflect"
	"slices"
	"strings"
)

// The reasons why an answer is not saved.
var (
	ErrNotSettings = errors.New("the answer does not hold the whole settings of a panel")
	ErrSecret      = errors.New("the answer holds a password or a key")
)

// contract has the fields that every USP Mini since 0.5.4 sends in every
// build, each with a value of the right type. A panel may send more.
//
//go:embed contract.json
var contract []byte

// secretEndings are the ends of the names of secret fields: pass, staPass,
// apPass, key. The others are for firmware that is still to come. Names such
// as passSet and keySet only say that there is a secret.
var secretEndings = []string{"pass", "password", "passwd", "key", "token", "secret"}

// districtKey ends like a secret, but is the number of a district.
var districtKey = []string{"clock", "miniDistrict", "key"}

// clean checks the settings that a panel sent and writes them anew. So the
// file holds only what was checked, also when a field came twice.
func clean(text []byte) ([]byte, error) {
	settings, err := Check(text)
	if err != nil {
		return nil, err
	}
	var out bytes.Buffer
	encoder := json.NewEncoder(&out)
	encoder.SetEscapeHTML(false)
	err = encoder.Encode(settings)
	return out.Bytes(), err
}

// Check reads the settings that a panel sent and makes sure that they are
// whole and hold no secrets.
func Check(text []byte) (map[string]any, error) {
	settings, err := read(text)
	if err != nil {
		return nil, ErrNotSettings
	}
	wanted, err := read(contract)
	if err != nil {
		return nil, err
	}
	if !fits(settings, wanted) || settings["mode"] != wanted["mode"] {
		return nil, ErrNotSettings
	}
	if path := findSecret(settings, nil); path != nil {
		return nil, fmt.Errorf("%w: %q", ErrSecret, path)
	}
	return settings, nil
}

// read takes a text that holds one JSON object and nothing else.
func read(text []byte) (map[string]any, error) {
	if !json.Valid(text) {
		return nil, ErrNotSettings
	}
	var object map[string]any
	decoder := json.NewDecoder(bytes.NewReader(text))
	decoder.UseNumber() // numbers stay as they are written
	return object, decoder.Decode(&object)
}

// fits says whether a value has everything that the wanted one has, with the
// same types. Every item of a list must fit the first one of the wanted list.
func fits(value, wanted any) bool {
	switch wanted := wanted.(type) {
	case map[string]any:
		object, isObject := value.(map[string]any)
		for name, inside := range wanted {
			if !fits(object[name], inside) {
				return false
			}
		}
		return isObject
	case []any:
		list, isList := value.([]any)
		for _, item := range list {
			if !fits(item, wanted[0]) {
				return false
			}
		}
		return isList
	default:
		return reflect.TypeOf(value) == reflect.TypeOf(wanted)
	}
}

// findSecret gives the path of a field with a secret name, or nil.
func findSecret(value any, path []string) []string {
	switch value := value.(type) {
	case map[string]any:
		for name, inside := range value {
			next := append(slices.Clone(path), name)
			if isSecret(name) && !slices.Equal(next, districtKey) {
				return next
			}
			if found := findSecret(inside, next); found != nil {
				return found
			}
		}
	case []any:
		for _, inside := range value {
			if found := findSecret(inside, append(slices.Clone(path), "[]")); found != nil {
				return found
			}
		}
	}
	return nil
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
