package main

import (
	"encoding/hex"
	"encoding/json"
	"errors"
	"io"
	"strings"
)

var errCharterLag = errors.New("Memory index differs from expected commit; verify the branch and retry after sync")

const charterID = "reference:wumode-collaboration"
const legacyCharterID = "reference:witchup-collaboration"
const charterSpace = "wumode"
const legacyCharterSpace = "witchup"

func acceptedCharterSpace(space string) bool {
	return space == charterSpace || space == legacyCharterSpace
}

// The caller obtains the expected commit from the authoritative branch,
// independently of the search index. Never fall back to a cached document.
func (p profile) readCharter(in io.Reader, out io.Writer, fetch func(string, []byte) ([]byte, error)) error {
	return p.readCharterMode(in, out, fetch, false)
}
func (p profile) readCharterMode(in io.Reader, out io.Writer, fetch func(string, []byte) ([]byte, error), strict bool) error {
	var request struct{ Commit string }
	raw, err := io.ReadAll(io.LimitReader(in, 1025))
	if err != nil || len(raw) > 1024 || json.Unmarshal(raw, &request) != nil || len(request.Commit) != 40 {
		return errors.New("provide the verified Memory branch head as commit")
	}
	if _, err := hex.DecodeString(request.Commit); err != nil {
		return invalid
	}
	search, err := p.searchCharter(request.Commit, charterID, fetch)
	if err != nil {
		if strict && !errors.Is(err, memoryMissing) || search.Commit != "" && search.Commit != request.Commit {
			return err
		}
		search, err = p.searchCharter(request.Commit, legacyCharterID, fetch)
		if err != nil {
			return err
		}
	}
	raw, foundNew, err := p.fetchCharterDocument(search, charterID, fetch)
	if err == nil && validCharterDocument(raw, charterID, search) {
		_, err = out.Write(append(raw, '\n'))
		return err
	}
	if strict && err != nil && !errors.Is(err, memoryMissing) {
		return err
	}
	if foundNew {
		return invalid
	}
	raw, _, err = p.fetchCharterDocument(search, legacyCharterID, fetch)
	if err != nil {
		return err
	}
	if !validCharterDocument(raw, legacyCharterID, search) {
		return invalid
	}
	_, err = out.Write(append(raw, '\n'))
	return err
}

func (p profile) searchCharter(commit, id string, fetch func(string, []byte) ([]byte, error)) (struct{ Commit, Snapshot string }, error) {
	var search struct{ Commit, Snapshot string }
	path, body, err := p.memoryRequest("search", strings.NewReader(`{"query":"`+id+`","limit":5}`))
	if err != nil {
		return search, err
	}
	raw, err := fetch(path, body)
	if err != nil {
		return search, err
	}
	if json.Unmarshal(raw, &search) != nil || search.Snapshot == "" {
		return search, invalid
	}
	if search.Commit != commit {
		return search, errCharterLag
	}
	return search, nil
}

func (p profile) fetchCharterDocument(search struct{ Commit, Snapshot string }, id string, fetch func(string, []byte) ([]byte, error)) ([]byte, bool, error) {
	query, _ := json.Marshal(map[string]string{"snapshot": search.Snapshot, "document_id": id})
	path, body, err := p.memoryRequest("document", strings.NewReader(string(query)))
	if err != nil {
		return nil, false, err
	}
	raw, err := fetch(path, body)
	if err != nil {
		return nil, false, err
	}
	var doc struct {
		ID string `json:"document_id"`
	}
	found := json.Unmarshal(raw, &doc) == nil && doc.ID == id
	return raw, found, nil
}

func validCharterDocument(raw []byte, id string, search struct{ Commit, Snapshot string }) bool {
	var doc struct {
		ID                         string `json:"document_id"`
		Commit, Snapshot, Markdown string
		Origin                     struct {
			Scope string
			Space string `json:"space_id"`
		}
	}
	return json.Unmarshal(raw, &doc) == nil && doc.Origin.Scope == "space" && acceptedCharterSpace(doc.Origin.Space) && doc.ID == id && doc.Commit == search.Commit && doc.Snapshot == search.Snapshot && strings.TrimSpace(doc.Markdown) != ""
}
