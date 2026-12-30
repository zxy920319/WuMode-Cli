package main

import (
	"slices"
	"time"
)

// Deck's standalone endpoint is scoped to the caller. Never stop, replace or
// attach to a resident instance. Probe the negotiated protocol before launch.
func (t doctorTarget) connectDeck(version string) (deckReply, error) {
	inv := deckInventory()
	if inv.Installation != "registered" || inv.Version != version || inv.Process != "not_running" {
		return deckReply{}, deckUnavailable
	}
	host, release, err := verifiedDeck(t.base, false)
	if err != nil {
		return deckReply{}, deckFailure("denied")
	}
	defer release()
	var info struct {
		Protocol int
		Headless int `json:"headless_protocol"`
		Reason   string
	}
	if deckInvoke(host, []string{"--local-client-info"}, nil, &info) != nil || info.Protocol != 1 || info.Headless != 1 || info.Reason == "distribution" || info.Reason == "webview" {
		return deckReply{}, deckOld
	}
	if deckInventory() != inv {
		return deckReply{}, deckUnavailable
	}
	var result deckReply
	err = deckPipeTimeout(host, "--headless-service", 30*time.Second, func(call deckCall) error {
		var e error
		result, e = deckExchange(call, deckRequest{Action: "capabilities"})
		return e
	})
	return result, err
}

func (e repairEngine) restoreEndpoint(j *repairJournal, item *repairItem, connect func(string) (deckReply, error)) error {
	release, err := relocationLock(e.target.records(), "doctor/resource/deck")
	if err != nil {
		item.State = "waiting"
		item.Reason = "resource_busy"
		return nil
	}
	defer release()
	item.State = "connecting"
	if err = e.persist(j); err != nil {
		return err
	}
	// A new connection is read-only. Reconnect once and independently
	// exercise capabilities on a second fresh transport, including on resume.
	for i := 0; i < 2; i++ {
		if e.target.cancelled(j.Run.ID) {
			item.State = "cancelled"
			return nil
		}
		result, err := connect(item.Before.Installed)
		if err == deckFailure("denied") {
			item.State = "authorization_required"
			item.Reason = "deck_trust_required"
			return nil
		}
		if err != nil || result.Code != "ok" || result.Epoch == 0 || result.State != "ready" || !slices.Contains(result.Actions, "capabilities") {
			item.State = "unverified"
			item.Reason = "standalone_connection_unverified"
			return nil
		}
	}
	after := *item.Before
	after.Observed = time.Now().Unix()
	after.result("DECK_CONNECTED", "deck.headless", "ready", "fresh_capabilities", "Standalone calls are available. The process exits after each call.")
	item.After = &after
	item.State = "verified"
	item.Reason = after.Reason
	return nil
}
