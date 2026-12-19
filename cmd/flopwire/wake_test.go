package main

import (
	"context"
	"encoding/json"
	"strings"
	"testing"
	"time"

	"github.com/flopwire/flopwire/internal/agent"
	"github.com/flopwire/flopwire/internal/busproto"
	"github.com/flopwire/flopwire/internal/retrieval/local"
)

func TestExplicitWakeCLIAndMCP(t *testing.T) {
	asCaller(t, claudeSelf)
	fa := startFakeAgent(t, func(r agent.Request) agent.Response {
		return agent.Response{OK: true, Sent: &busproto.SendResponse{ID: "mwake", ThreadID: "mwake", State: busproto.StateQueued, WakeRequested: r.Send.Wake, Intent: busproto.IntentInform, Sent: t0, ExpiresAt: t0.Add(time.Hour), To: busproto.Recipient{Session: peerID, Agent: "codex", User: "gary@example.test", Live: true, WakeSupported: true}}}
	})
	out, err := cli(t, fa, "", "send", peerID, "--wake", "--", "synthetic wake")
	if err != nil || !strings.Contains(out, "may start a new turn and consume usage") {
		t.Fatalf("CLI warning: %q %v", out, err)
	}
	request := fa.requests()[0]
	if request.Op != "wake-send-v1" || !request.Send.Wake {
		t.Fatalf("CLI request: %+v", request)
	}
	r := &retriever{caller: func(context.Context) (local.Caller, bool) { return *claudeSelf, true }, busSocket: fa.sock}
	raw, err := mcpCall(t.Context(), r, "flopwire_send", map[string]any{"to": peerID, "message": "synthetic wake", "wake": true})
	var receipt sendJSON
	if err != nil || json.Unmarshal([]byte(raw), &receipt) != nil || !receipt.WakeRequested || receipt.Arrives != "wake_requested" || !strings.Contains(receipt.Outcome, "not confirmed") {
		t.Fatalf("MCP receipt: %q %v", raw, err)
	}
	request = fa.requests()[1]
	if request.Op != "wake-send-v1" || !request.Send.Wake {
		t.Fatalf("MCP request: %+v", request)
	}
	_, err = cli(t, fa, "", "send", peerID, "--", "ordinary")
	if err != nil {
		t.Fatal(err)
	}
	request = fa.requests()[2]
	if request.Op != "send" || request.Send.Wake {
		t.Fatal("ordinary send requested wake")
	}
}

func TestInboxWakeOutcomeRendering(t *testing.T) {
	asCaller(t, claudeSelf)
	at := t0.Add(2 * time.Second)
	fa := startFakeAgent(t, func(r agent.Request) agent.Response {
		return agent.Response{OK: true, Inbox: &busproto.InboxResponse{Messages: []busproto.InboxItem{
			{
				Envelope: busproto.Envelope{
					ID: "m-fail", ThreadID: "m-fail", From: claudeSelf.SessionID, FromAgent: "claude",
					ToSession: peerID, ToAgent: "antigravity", ToUser: "gary@example.test", Addressed: "session",
					Intent: busproto.IntentInform, Body: "wake fail", Sent: t0, ExpiresAt: t0.Add(time.Hour),
					WakeRequested: true,
				},
				Direction: "sent", State: busproto.StateQueued,
				WakeOutcome: busproto.WakeOutcomeFailed, WakeReason: busproto.WakeReasonComposerNotReady, WakeAt: &at,
			},
			{
				Envelope: busproto.Envelope{
					ID: "m-sub", ThreadID: "m-sub", From: claudeSelf.SessionID, FromAgent: "claude",
					ToSession: peerID, ToAgent: "antigravity", ToUser: "gary@example.test", Addressed: "session",
					Intent: busproto.IntentInform, Body: "wake ok", Sent: t0, ExpiresAt: t0.Add(time.Hour),
					WakeRequested: true,
				},
				Direction: "sent", State: busproto.StateQueued,
				WakeOutcome: busproto.WakeOutcomeSubmitted, WakeAt: &at,
			},
		}}}
	})

	raw, stderr, err := cliJSON(t, fa, "", "inbox", "--sent")
	if err != nil || stderr != "" {
		t.Fatalf("cliJSON err=%v stderr=%q", err, stderr)
	}
	var got inboxJSON
	if err := json.Unmarshal([]byte(raw), &got); err != nil {
		t.Fatalf("json decode: %v\n%s", err, raw)
	}
	if len(got.Messages) != 2 {
		t.Fatalf("messages = %d", len(got.Messages))
	}
	if m := got.Messages[0]; m.WakeOutcome != busproto.WakeOutcomeFailed || m.WakeReason != busproto.WakeReasonComposerNotReady || m.WakeAt == nil {
		t.Fatalf("failed json entry = %+v", m)
	}
	if m := got.Messages[1]; m.WakeOutcome != busproto.WakeOutcomeSubmitted || m.WakeAt == nil {
		t.Fatalf("submitted json entry = %+v", m)
	}

	txt, err := cli(t, fa, "", "inbox", "--sent", "--text")
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(txt, "wake: failed (composer_not_ready); message stays queued for hooks") {
		t.Fatalf("missing failed wake line:\n%s", txt)
	}
	if !strings.Contains(txt, "wake: submitted (waiting for hook delivery)") {
		t.Fatalf("missing submitted wake line:\n%s", txt)
	}
}
