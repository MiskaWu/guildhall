package tracker

import (
	"bytes"
	_ "embed"
	"encoding/json"
	"fmt"
	"io"
)

// This file reads the flow file (rules 15 to 18 of port.go).

//go:embed default_flow.json
var defaultFlow []byte

// Flow is how tickets of each kind move. Get one from ParseFlow or DefaultFlow.
type Flow struct{ file flowFile }

// flowFile is the format of the flow file.
type flowFile struct {
	Categories []Category        `json:"categories"`
	Kinds      map[Kind]kindFlow `json:"kinds"`
}

type kindFlow struct {
	Name string `json:"name"`
	// SameAs takes everything but the name from another kind.
	SameAs        Kind             `json:"sameAs"`
	Initial       string           `json:"initial"`
	InitialByRole map[Role]opening `json:"initialByRole"`
	ReviewerRoles []Role           `json:"reviewerRoles"` // empty: any role
	States        []stateFlow      `json:"states"`
	Actions       []actionFlow     `json:"actions"`
}

// opening is where a ticket starts when somebody with a certain role opens it.
type opening struct {
	State string `json:"state"`
	Needs []Need `json:"needs"`
}

type stateFlow struct {
	Key      string   `json:"key"`
	Name     string   `json:"name"`
	Category Category `json:"category"`
	Turn     Seat     `json:"turn"`    // open states only; not manager
	Outcome  string   `json:"outcome"` // closed states only: done or dropped
	Retired  bool     `json:"retired"`
}

type actionFlow struct {
	Key  string   `json:"key"`
	Name string   `json:"name"`
	From []string `json:"from"`
	To   string   `json:"to"`
	// Who holds seats (reporter, assignee, reviewer), roles, or manager for
	// every managing role; one of them is enough.
	Who   []string `json:"who"`
	Needs []Need   `json:"needs"`
}

// DefaultFlow is the flow built into the program.
func DefaultFlow() *Flow {
	f, err := ParseFlow(defaultFlow)
	if err != nil {
		panic("tracker: the built-in flow: " + err.Error())
	}
	return f
}

// ParseFlow reads a flow file. The error says what is wrong with it, for the
// person who wrote it.
//
// TODO(task 1): only the format is checked so far, not rules 17 and 18.
func ParseFlow(raw []byte) (*Flow, error) {
	dec := json.NewDecoder(bytes.NewReader(raw))
	dec.DisallowUnknownFields()
	var f flowFile
	if err := dec.Decode(&f); err != nil {
		return nil, fmt.Errorf("not a flow file: %w", err)
	}
	if dec.Decode(new(any)) != io.EOF {
		return nil, fmt.Errorf("not a flow file: more than one JSON value")
	}
	for _, k := range Kinds() {
		if _, ok := f.Kinds[k]; !ok {
			return nil, fmt.Errorf("kind %q is missing", k)
		}
	}
	return &Flow{f}, nil
}
