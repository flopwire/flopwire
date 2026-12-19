package bus_test

import (
	"context"
	"slices"
	"testing"
	"time"

	"github.com/flopwire/flopwire/internal/busproto"
)

func TestExplicitWakeRequiresOwnLiveSupportedRecipient(t *testing.T) {
	tm := newTeam(t)
	target := live("g-wake-0001", "codex", "/x", false)
	target.WakeSupported = true
	tm.present(tm.garyLinux, target)
	wake := func(r *busproto.SendRequest) { r.Wake = true }
	before := tm.count(`SELECT count(*) FROM bus_messages`)
	for _, to := range []string{"g-web", "a-api", "@gary"} {
		if _, err := tm.send(tm.garyMac, "g-api-1111", to, "not sent", wake); code(err) != busproto.CodeBadRequest {
			t.Fatalf("target %s: %v", to, err)
		}
	}
	if n := tm.count(`SELECT count(*) FROM bus_messages`); n != before {
		t.Fatal("invalid wakes stored messages")
	}
	r := tm.mustSend(tm.garyMac, "g-api-1111", target.SessionID, "wake me", wake)
	if !r.WakeRequested || !r.To.WakeSupported {
		t.Fatalf("receipt: %+v", r)
	}
	polled := tm.present(tm.garyLinux, target)
	if len(polled.Messages) != 1 || !polled.Messages[0].WakeRequested {
		t.Fatalf("wake not routed across devices: %+v", polled)
	}
	inbox, err := tm.s.Inbox(context.Background(), tm.garyMac, busproto.InboxQuery{Session: "g-api-1111", SentOnly: true})
	if err != nil || len(inbox.Messages) != 1 || !inbox.Messages[0].WakeRequested {
		t.Fatalf("wake not retained: %+v %v", inbox, err)
	}
	// Ordinary sends never inherit wake, even in a reply to a wake request.
	reply := tm.mustSend(tm.garyLinux, target.SessionID, "g-api", "reply", replyTo(r.ID))
	if reply.WakeRequested {
		t.Fatal("reply inherited wake")
	}
	// An older receiving device stops advertising support and rejects new wakes.
	target.WakeSupported = false
	tm.present(tm.garyLinux, target)
	if _, err := tm.send(tm.garyMac, "g-api-1111", target.SessionID, "old recipient", wake); code(err) != busproto.CodeBadRequest {
		t.Fatalf("old recipient: %v", err)
	}
}

func TestWakeOutcomeAckAndInbox(t *testing.T) {
	ctx := context.Background()
	tm := newTeam(t)
	target := live("g-wake-0002", "antigravity", "/x", false)
	target.WakeSupported = true
	tm.present(tm.garyLinux, target)
	wake := func(r *busproto.SendRequest) { r.Wake = true }

	failedMsg := tm.mustSend(tm.garyMac, "g-api-1111", target.SessionID, "wake fail", wake)
	okMsg := tm.mustSend(tm.garyMac, "g-api-1111", target.SessionID, "wake ok", wake)
	plainMsg := tm.mustSend(tm.garyMac, "g-api-1111", target.SessionID, "no wake")
	at := tm.now

	// Invalid outcomes and reasons are refused before mutating state.
	for _, bad := range []busproto.WakeReport{
		{ID: failedMsg.ID, Outcome: "unknown", At: at},
		{ID: failedMsg.ID, Outcome: busproto.WakeOutcomeSubmitted, Reason: busproto.WakeReasonPaneChanged, At: at},
		{ID: failedMsg.ID, Outcome: busproto.WakeOutcomeFailed, Reason: "Bad Reason!", At: at},
		{ID: failedMsg.ID, Outcome: busproto.WakeOutcomeFailed, Reason: "", At: at},
	} {
		if _, err := tm.s.Ack(ctx, tm.garyLinux, busproto.AckRequest{Wakes: []busproto.WakeReport{bad}}); code(err) != busproto.CodeBadRequest {
			t.Fatalf("bad report %+v: got %v, want bad_request", bad, err)
		}
	}

	// Wrong device cannot report wake outcome for a message it does not hold.
	resp, err := tm.s.Ack(ctx, tm.alexMac, busproto.AckRequest{Wakes: []busproto.WakeReport{
		{ID: failedMsg.ID, Outcome: busproto.WakeOutcomeFailed, Reason: busproto.WakeReasonComposerNotReady, At: at},
	}})
	if err != nil || len(resp.Wakes) != 0 || !slices.Equal(resp.WakeRejected, []string{failedMsg.ID}) {
		t.Fatalf("wrong user ack: resp=%+v err=%v", resp, err)
	}

	// Recipient device reports failed, submitted, and non-wake message.
	resp, err = tm.s.Ack(ctx, tm.garyLinux, busproto.AckRequest{Wakes: []busproto.WakeReport{
		{ID: failedMsg.ID, Outcome: busproto.WakeOutcomeFailed, Reason: busproto.WakeReasonComposerNotReady, At: at},
		{ID: okMsg.ID, Outcome: busproto.WakeOutcomeSubmitted, At: at},
		{ID: plainMsg.ID, Outcome: busproto.WakeOutcomeSubmitted, At: at},
	}})
	if err != nil {
		t.Fatal(err)
	}
	if !slices.Equal(resp.Wakes, []string{failedMsg.ID, okMsg.ID}) || !slices.Equal(resp.WakeRejected, []string{plainMsg.ID}) {
		t.Fatalf("ack resp=%+v", resp)
	}

	// Idempotent retry returns already-recorded ids in Wakes without overwriting them.
	resp, err = tm.s.Ack(ctx, tm.garyLinux, busproto.AckRequest{Wakes: []busproto.WakeReport{
		{ID: failedMsg.ID, Outcome: busproto.WakeOutcomeSubmitted, At: at.Add(time.Minute)},
	}})
	if err != nil || !slices.Equal(resp.Wakes, []string{failedMsg.ID}) || len(resp.WakeRejected) != 0 {
		t.Fatalf("idempotent ack: resp=%+v err=%v", resp, err)
	}

	// Cross-device sender sees wake outcome, reason, and timestamp in inbox --sent.
	inbox, err := tm.s.Inbox(ctx, tm.garyMac, busproto.InboxQuery{Session: "g-api-1111", SentOnly: true})
	if err != nil {
		t.Fatal(err)
	}
	byID := map[string]busproto.InboxItem{}
	for _, m := range inbox.Messages {
		byID[m.ID] = m
	}
	if fm := byID[failedMsg.ID]; fm.WakeOutcome != busproto.WakeOutcomeFailed || fm.WakeReason != busproto.WakeReasonComposerNotReady || fm.WakeAt == nil {
		t.Fatalf("failedMsg inbox item: %+v", fm)
	}
	if om := byID[okMsg.ID]; om.WakeOutcome != busproto.WakeOutcomeSubmitted || om.WakeReason != "" || om.WakeAt == nil {
		t.Fatalf("okMsg inbox item: %+v", om)
	}
	if pm := byID[plainMsg.ID]; pm.WakeOutcome != "" || pm.WakeReason != "" || pm.WakeAt != nil {
		t.Fatalf("plainMsg inbox item: %+v", pm)
	}
}
