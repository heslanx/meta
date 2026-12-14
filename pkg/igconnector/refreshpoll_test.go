// mautrix-meta - A Matrix-Facebook Messenger and Instagram DM puppeting bridge.
// Copyright (C) 2026 Tulir Asokan
//
// This program is free software: you can redistribute it and/or modify
// it under the terms of the GNU Affero General Public License as published by
// the Free Software Foundation, either version 3 of the License, or
// (at your option) any later version.
//
// This program is distributed in the hope that it will be useful,
// but WITHOUT ANY WARRANTY; without even the implied warranty of
// MERCHANTABILITY or FITNESS FOR A PARTICULAR PURPOSE.  See the
// GNU Affero General Public License for more details.
//
// You should have received a copy of the GNU Affero General Public License
// along with this program.  If not, see <https://www.gnu.org/licenses/>.

package igconnector

import (
	"context"
	"database/sql"
	"errors"
	"path/filepath"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/rs/zerolog"
	"go.mau.fi/util/dbutil"
	"maunium.net/go/mautrix/bridgev2"
	"maunium.net/go/mautrix/bridgev2/commands"
	"maunium.net/go/mautrix/bridgev2/database"
	"maunium.net/go/mautrix/bridgev2/networkid"
	"maunium.net/go/mautrix/event"

	"go.mau.fi/mautrix-meta/pkg/metaid"
)

type attachFixture struct {
	connector *IGConnector
	matrix    *pollMatrixStub
	portal    *bridgev2.Portal
	card      *database.Message
}

func newAttachFixture(t *testing.T) *attachFixture {
	t.Helper()
	ctx := context.Background()
	db, err := dbutil.NewWithDialect(filepath.Join(t.TempDir(), "bridge.db"), "sqlite3")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = db.Close() })
	f := &attachFixture{matrix: &pollMatrixStub{}, connector: &IGConnector{}}
	bridge := bridgev2.NewBridge("test", db, zerolog.Nop(), nil, f.matrix, f.connector, commands.NewProcessor)
	bridge.BackgroundCtx = ctx
	f.connector.Bridge = bridge
	if err = bridge.DB.Upgrade(ctx); err != nil {
		t.Fatal(err)
	}
	f.portal = &bridgev2.Portal{Bridge: bridge, Portal: &database.Portal{
		PortalKey: networkid.PortalKey{ID: "thread"}, MXID: "!room:example.com",
		Metadata: &metaid.PortalMetadata{IGID: "send-thread", IGThreadID: "history-thread"},
	}}
	if err = bridge.DB.Portal.Insert(ctx, f.portal.Portal); err != nil {
		t.Fatal(err)
	}
	if err = bridge.DB.Ghost.Insert(ctx, &database.Ghost{ID: "card-ghost"}); err != nil {
		t.Fatal(err)
	}
	f.card = &database.Message{
		ID: metaid.MakeFBMessageID("77"), MXID: "$card", Room: f.portal.PortalKey, SenderID: "card-ghost",
		Timestamp: time.Unix(1700000000, 0),
		Metadata: &metaid.MessageMetadata{
			PostbackButtons: []*metaid.PostbackButton{{Title: "Guide", Payload: "payload-a", CTAType: "postback"}},
			QuickReplies:    []*metaid.PostbackButton{{Title: "Maybe", Payload: "payload-b", CTAType: metaid.CTATypeQuickReply}},
		},
	}
	if err = bridge.DB.Message.Insert(ctx, f.card); err != nil {
		t.Fatal(err)
	}
	return f
}

func (f *attachFixture) attach(card *database.Message) (bool, error) {
	return f.connector.attachButtonPoll(context.Background(), f.portal, card)
}

func (f *attachFixture) polls() []pollSend { return f.matrix.sendsOf(event.EventUnstablePollStart) }

func (f *attachFixture) parts(t *testing.T) []*database.Message {
	t.Helper()
	parts, err := f.connector.Bridge.DB.Message.GetAllPartsByID(context.Background(), "", f.card.ID)
	if err != nil {
		t.Fatal(err)
	}
	return parts
}

func TestAttachButtonPollDoesNotCreateLatePoll(t *testing.T) {
	f := newAttachFixture(t)
	for range 2 {
		attached, err := f.attach(f.card)
		if err != nil || attached || len(f.polls()) != 0 || len(f.parts(t)) != 1 {
			t.Fatalf("refresh without a poll: attached=%v err=%v polls=%d parts=%d", attached, err, len(f.polls()), len(f.parts(t)))
		}
		f.restart()
	}
	if len(f.matrix.sends) != 0 {
		t.Fatal("refresh sent a Matrix event")
	}
}

func TestAttachButtonPollSkips(t *testing.T) {
	ctx := context.Background()
	t.Run("poll already stored", func(t *testing.T) {
		f := newAttachFixture(t)
		existing := *f.card
		existing.PartID, existing.MXID = metaid.ButtonPollPartID, "$old-poll"
		existing.Metadata = &metaid.MessageMetadata{ButtonPoll: true, PostbackButtons: f.card.Metadata.(*metaid.MessageMetadata).PostbackButtons}
		if err := f.connector.Bridge.DB.Message.Insert(ctx, &existing); err != nil {
			t.Fatal(err)
		}
		if attached, err := f.attach(f.card); attached || err != nil || len(f.matrix.sends) != 0 {
			t.Errorf("attach = %v, %v with %d sends", attached, err, len(f.matrix.sends))
		}
		parts := f.parts(t)
		if len(parts) != 2 || parts[1].MXID != "$old-poll" || !isButtonPoll(parts[1]) || len(parts[1].Metadata.(*metaid.MessageMetadata).PostbackButtons) != 1 {
			t.Fatalf("stored poll changed: %+v", parts)
		}
	})
	t.Run("nothing to tap or nowhere to send", func(t *testing.T) {
		f := newAttachFixture(t)
		for name, card := range map[string]*database.Message{
			"no buttons":  {ID: f.card.ID, MXID: "$x", Room: f.card.Room, Metadata: &metaid.MessageMetadata{}},
			"no event":    {ID: f.card.ID, Room: f.card.Room, Metadata: f.card.Metadata},
			"the poll":    {ID: f.card.ID, PartID: metaid.ButtonPollPartID, MXID: "$x", Room: f.card.Room, Metadata: &metaid.MessageMetadata{ButtonPoll: true, QuickReplies: f.card.Metadata.(*metaid.MessageMetadata).QuickReplies}},
			"a vote":      {ID: f.card.ID, PartID: buttonVotePartPrefix + "1", MXID: "$x", Room: f.card.Room, Metadata: f.card.Metadata},
			"no metadata": {ID: f.card.ID, MXID: "$x", Room: f.card.Room},
		} {
			if attached, err := f.attach(card); attached || err != nil {
				t.Errorf("%s: attach = %v, %v", name, attached, err)
			}
		}
		if len(f.matrix.sends) != 0 {
			t.Errorf("sent %d events", len(f.matrix.sends))
		}
	})
}

func TestAttachButtonPollConcurrentRecovery(t *testing.T) {
	for _, pending := range []bool{false, true} {
		f := newAttachFixture(t)
		var want int32
		if pending {
			f.seedPending(t)
			want = 1
		}
		var wg sync.WaitGroup
		var attached atomic.Int32
		for range 8 {
			wg.Add(1)
			go func() {
				defer wg.Done()
				ok, err := f.attach(f.card)
				if err != nil {
					t.Error(err)
				} else if ok {
					attached.Add(1)
				}
			}()
		}
		wg.Wait()
		if attached.Load() != want || len(f.matrix.sends) != 0 || len(f.parts(t)) != int(want)+1 {
			t.Errorf("pending=%v: attached %d times, %d events sent, %d parts", pending, attached.Load(), len(f.matrix.sends), len(f.parts(t)))
		}
	}
}

const (
	failPollRowInserts  = `CREATE TRIGGER fail_poll_rows BEFORE INSERT ON message WHEN NEW.part_id = 'buttonpoll' BEGIN SELECT RAISE(ABORT, 'injected insert failure'); END`
	allowPollRowInserts = `DROP TRIGGER fail_poll_rows`
)

func (f *attachFixture) exec(t *testing.T, query string) {
	t.Helper()
	if _, err := f.connector.Bridge.DB.Exec(context.Background(), query); err != nil {
		t.Fatal(err)
	}
}

func (f *attachFixture) restart() {
	f.connector = &IGConnector{Bridge: f.connector.Bridge}
}

func setInsertRetryWait(t *testing.T, wait func(context.Context, int)) {
	t.Helper()
	old := waitBeforeButtonPollInsertRetry
	waitBeforeButtonPollInsertRetry = wait
	t.Cleanup(func() { waitBeforeButtonPollInsertRetry = old })
}

func (f *attachFixture) markerValue() (string, error) {
	return f.connector.Bridge.DB.KV.GetWithError(context.Background(), pendingButtonPollKey(f.card))
}

func (f *attachFixture) seedPending(t *testing.T) {
	t.Helper()
	// A record saved by the previous refresh implementation after a successful Matrix send.
	const raw = `{"event_id":"$sent1","part_id":"buttonpoll","portal_id":"thread","receiver":"","message_id":"fb:77","sender_id":"card-ghost","timestamp":"2023-11-14T22:13:20Z","metadata":{"button_poll":true,"postback_buttons":[{"title":"Guide","payload":"payload-a","cta_type":"postback"}],"quick_replies":[{"title":"Maybe","payload":"payload-b","cta_type":"quick_reply"}]}}`
	if err := f.connector.Bridge.DB.KV.SetWithError(context.Background(), pendingButtonPollKey(f.card), raw); err != nil {
		t.Fatal(err)
	}
}

func TestAttachButtonPollPendingInsertSurvivesRestart(t *testing.T) {
	f := newAttachFixture(t)
	f.seedPending(t)
	f.exec(t, failPollRowInserts)
	var retries int
	setInsertRetryWait(t, func(context.Context, int) { retries++ })
	for range 2 {
		retries = 0
		if attached, err := f.attach(f.card); attached || err == nil {
			t.Fatalf("attach with a failing insert = %v, %v", attached, err)
		}
		if len(f.matrix.sends) != 0 || retries != buttonPollInsertAttempts-1 || len(f.parts(t)) != 1 {
			t.Fatalf("%d events sent, %d retries, %d parts", len(f.matrix.sends), retries, len(f.parts(t)))
		}
		if _, err := f.markerValue(); err != nil {
			t.Fatalf("the record must stay until the row is saved: %v", err)
		}
		f.restart()
	}
	f.exec(t, allowPollRowInserts)
	if attached, err := f.attach(f.card); !attached || err != nil {
		t.Fatalf("attach once the database works = %v, %v", attached, err)
	}
	parts := f.parts(t)
	if len(f.matrix.sends) != 0 || len(parts) != 2 {
		t.Fatalf("%d events sent, %d parts", len(f.matrix.sends), len(parts))
	}
	poll := parts[1]
	meta := poll.Metadata.(*metaid.MessageMetadata)
	if poll.PartID != metaid.ButtonPollPartID || poll.MXID != "$sent1" || poll.SenderID != "card-ghost" || poll.Room != f.card.Room ||
		!poll.Timestamp.Equal(f.card.Timestamp) || !isButtonPoll(poll) || len(meta.PostbackButtons) != 1 || len(meta.QuickReplies) != 1 {
		t.Errorf("the saved poll isn't the one that was sent: %+v (%+v)", poll, meta)
	}
	if _, err := f.markerValue(); !errors.Is(err, sql.ErrNoRows) {
		t.Errorf("the record must be gone once the row is saved: %v", err)
	}
	f.restart()
	if again, err := f.attach(f.card); again || err != nil || len(f.matrix.sends) != 0 || len(f.parts(t)) != 2 {
		t.Errorf("a later attach = %v, %v with %d events, %d parts", again, err, len(f.matrix.sends), len(f.parts(t)))
	}
}

func TestAttachButtonPollRetriesPendingInsert(t *testing.T) {
	f := newAttachFixture(t)
	f.seedPending(t)
	f.exec(t, failPollRowInserts)
	var retries int
	setInsertRetryWait(t, func(context.Context, int) {
		if retries++; retries == 1 {
			f.exec(t, allowPollRowInserts)
		}
	})
	if attached, err := f.attach(f.card); !attached || err != nil {
		t.Fatalf("attach = %v, %v", attached, err)
	}
	if len(f.matrix.sends) != 0 || len(f.parts(t)) != 2 || retries != 1 {
		t.Errorf("%d events sent, %d parts, %d retries", len(f.matrix.sends), len(f.parts(t)), retries)
	}
	if _, err := f.markerValue(); !errors.Is(err, sql.ErrNoRows) {
		t.Errorf("pending record wasn't removed: %v", err)
	}
}

func TestAttachButtonPollUnreadablePendingRecordNeverResends(t *testing.T) {
	f := newAttachFixture(t)
	f.connector.Bridge.DB.KV.Set(context.Background(), pendingButtonPollKey(f.card), "not json")
	if attached, err := f.attach(f.card); attached || err == nil {
		t.Fatalf("attach = %v, %v", attached, err)
	}
	f.connector.Bridge.DB.KV.Set(context.Background(), pendingButtonPollKey(f.card), `{"event_id":"$x"}`)
	if attached, err := f.attach(f.card); attached || err == nil {
		t.Fatalf("attach with an incomplete record = %v, %v", attached, err)
	}
	if len(f.matrix.sends) != 0 || len(f.parts(t)) != 1 {
		t.Errorf("%d events sent, %d parts: the poll may already exist, so nothing may be sent", len(f.matrix.sends), len(f.parts(t)))
	}
}
