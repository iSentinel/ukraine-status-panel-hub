// Package source reads values from devices and servers at home: a UPS, a
// Proxmox server and Home Assistant. To add a kind of source: a type with a Read function
// here, a line in New and its fields in the package config.
package source

import (
	"context"
	"fmt"
	"math"
	"time"

	"github.com/iSentinel/ukraine-status-panel-hub/internal/config"
	"github.com/iSentinel/ukraine-status-panel-hub/internal/values"
)

const (
	interval = time.Minute      // between two requests to one source
	timeout  = 10 * time.Second // for one request
	freshFor = 180              // seconds a panel takes the values as fresh
	keepFor  = 600              // seconds it then shows them as old ones
)

// Reader asks one source for its values.
type Reader interface {
	Read(ctx context.Context) (values.Screen, error)
}

// Tokens are the secrets of the sources.
type Tokens struct{ Proxmox, HomeAssistant string }

// New makes the reader for a source from the file. It returns nil for a
// source that sends its values to the Hub by itself.
func New(source config.Source, language string, tokens Tokens) (Reader, error) {
	text := words[language]
	switch source.Type {
	case config.TypeNUT:
		return nut{source, text}, nil
	case config.TypeProxmox:
		return newProxmox(source, text, tokens.Proxmox)
	case config.TypeHomeAssistant:
		return newHomeAssistant(source, tokens.HomeAssistant)
	case config.TypeValues:
		return nil, nil
	}
	return nil, fmt.Errorf("unknown type %q", source.Type)
}

// Watch asks a source once per interval until ctx ends.
func Watch(ctx context.Context, name string, reader Reader, board *values.Board) {
	ticker := time.NewTicker(interval)
	defer ticker.Stop()
	for {
		limited, cancel := context.WithTimeout(ctx, timeout)
		screen, err := reader.Read(limited)
		cancel()
		if err == nil {
			err = board.Put(name, screen, time.Now())
		}
		if err != nil && ctx.Err() == nil {
			board.Fail(name, err)
		}
		select {
		case <-ctx.Done():
			return
		case <-ticker.C:
		}
	}
}

// texts are the words that a source writes on the screen of a panel.
type texts struct {
	charge, load, left, onMains, onBattery, hours string
	cpu, memory, storage, guests, nodes           string
}

var words = map[string]texts{
	"uk": {"Заряд", "Навантаження", "Залишилось", "Від мережі", "Від батареї", "год",
		"Процесор", "Пам'ять", "Сховище", "ВМ працюють", "Сервери"},
	"ru": {"Заряд", "Нагрузка", "Осталось", "От сети", "От батареи", "ч",
		"Процессор", "Память", "Хранилище", "ВМ работают", "Серверы"},
	"en": {"Charge", "Load", "Time left", "On mains", "On battery", "h",
		"CPU", "Memory", "Storage", "VMs running", "Servers"},
}

// percentItem is a value in percent. A value that is not known stays empty:
// the panel shows a dash, never zero.
func percentItem(name string, value *float64) values.Item {
	digits := 0
	item := values.Item{Name: name, Unit: "%", Digits: &digits}
	if value != nil {
		item.Value = math.Round(*value)
	}
	return item
}
