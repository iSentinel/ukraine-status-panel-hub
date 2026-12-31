package config

import (
	"errors"
	"fmt"
)

// Group is a number of panels that work together. Panels outside the groups
// are set up and work on their own.
type Group struct {
	Main    string   `json:"main"`    // the panel whose settings the others take
	Others  []string `json:"others"`  // the panels that follow it
	Screens bool     `json:"screens"` // whether all show the same screen at a time
}

// checkGroups checks the groups. A panel follows one main panel at most.
func checkGroups(file *File) error {
	used := map[string]bool{}
	for i, group := range file.Groups {
		if len(group.Others) == 0 {
			return fmt.Errorf(`group %d: "others" must name at least one panel`, i+1)
		}
		for _, name := range append([]string{group.Main}, group.Others...) {
			if !file.hasPanel(name) {
				return fmt.Errorf("group %d: there is no panel %q", i+1, name)
			}
			if used[name] {
				return errors.New("a panel can be in one group only, and once: " + name)
			}
			used[name] = true
		}
	}
	return nil
}
