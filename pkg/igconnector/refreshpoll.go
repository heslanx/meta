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
	"crypto/sha256"
	"database/sql"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"slices"
	"time"

	"github.com/rs/zerolog"
	"maunium.net/go/mautrix/bridgev2"
	"maunium.net/go/mautrix/bridgev2/database"
	"maunium.net/go/mautrix/bridgev2/networkid"
	"maunium.net/go/mautrix/id"

	"go.mau.fi/mautrix-meta/pkg/metaid"
)

// buttonPollInsertAttempts bounds retries when recovering an already-sent poll row.
const buttonPollInsertAttempts = 3

// waitBeforeButtonPollInsertRetry pauses between two insert attempts. It is a variable so tests
// can retry without waiting.
var waitBeforeButtonPollInsertRetry = func(ctx context.Context, attempt int) {
	timer := time.NewTimer(time.Duration(attempt) * 200 * time.Millisecond)
	defer timer.Stop()
	select {
	case <-ctx.Done():
	case <-timer.C:
	}
}

// pendingButtonPoll is the durable record of a button poll that reached Matrix but whose database
// row couldn't be saved. It holds everything the row needs, so a later refresh, even after a
// restart, finishes the insert and never sends the poll a second time.
type pendingButtonPoll struct {
	EventID          id.EventID              `json:"event_id"`
	PartID           networkid.PartID        `json:"part_id"`
	PortalID         networkid.PortalID      `json:"portal_id"`
	Receiver         networkid.UserLoginID   `json:"receiver"`
	MessageID        networkid.MessageID     `json:"message_id"`
	SenderID         networkid.UserID        `json:"sender_id"`
	SenderMXID       id.UserID               `json:"sender_mxid,omitempty"`
	Timestamp        time.Time               `json:"timestamp"`
	IsDoublePuppeted bool                    `json:"is_double_puppeted,omitempty"`
	Metadata         *metaid.MessageMetadata `json:"metadata"`
}

// message is the database row of the poll.
func (p *pendingButtonPoll) message() *database.Message {
	return &database.Message{
		ID:               p.MessageID,
		PartID:           p.PartID,
		MXID:             p.EventID,
		Room:             networkid.PortalKey{ID: p.PortalID, Receiver: p.Receiver},
		SenderID:         p.SenderID,
		SenderMXID:       p.SenderMXID,
		Timestamp:        p.Timestamp,
		IsDoublePuppeted: p.IsDoublePuppeted,
		Metadata:         p.Metadata,
	}
}

// pendingButtonPollKey is the bridge KV key of the pending record of a card's poll. It is a hash
// because portal and message IDs contain separators of their own.
func pendingButtonPollKey(card *database.Message) database.Key {
	sum := sha256.Sum256([]byte(tapKey(card.Room, card.ID, 0, "")))
	return database.Key("ig_button_poll_pending:" + hex.EncodeToString(sum[:]))
}

// loadPendingButtonPoll returns the pending record of a card's poll, or nil if it has none. A
// record that can't be read is an error, not "none": sending anyway could duplicate the poll.
func (ic *IGConnector) loadPendingButtonPoll(ctx context.Context, card *database.Message) (*pendingButtonPoll, error) {
	key := pendingButtonPollKey(card)
	raw, err := ic.Bridge.DB.KV.GetWithError(ctx, key)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, nil
	} else if err != nil {
		return nil, fmt.Errorf("failed to read the pending button poll: %w", err)
	}
	var pending pendingButtonPoll
	if err = json.Unmarshal([]byte(raw), &pending); err != nil {
		return nil, fmt.Errorf("pending button poll %q is unreadable: %w", key, err)
	} else if pending.EventID == "" || pending.PartID != metaid.ButtonPollPartID || pending.MessageID != card.ID || pending.Metadata == nil {
		return nil, fmt.Errorf("pending button poll %q is incomplete", key)
	}
	return &pending, nil
}

// insertButtonPollRow saves the row of a poll that was already sent. A few quick retries ride out
// a busy database, because a failure here is what leaves a sent poll without a row.
func (ic *IGConnector) insertButtonPollRow(ctx context.Context, row *database.Message) error {
	var err error
	for attempt := 1; attempt <= buttonPollInsertAttempts; attempt++ {
		if err = ic.Bridge.DB.Message.Insert(ctx, row); err == nil {
			return nil
		}
		if attempt < buttonPollInsertAttempts {
			waitBeforeButtonPollInsertRetry(ctx, attempt)
		}
	}
	return err
}

// attachButtonPoll recovers the row of an already-sent poll. New polls sent during refresh
// appear at the end of the timeline, even with the old card's timestamp, so it never creates one.
func (ic *IGConnector) attachButtonPoll(ctx context.Context, portal *bridgev2.Portal, card *database.Message) (bool, error) {
	meta, ok := card.Metadata.(*metaid.MessageMetadata)
	if !ok || meta == nil || len(meta.TapButtons()) == 0 || isMatrixOnlyButtonPart(card) || card.MXID == "" || portal.MXID == "" {
		return false, nil
	}
	ic.pollAttachLock.Lock()
	defer ic.pollAttachLock.Unlock()
	parts, err := ic.Bridge.DB.Message.GetAllPartsByID(ctx, portal.Receiver, card.ID)
	if err != nil {
		return false, fmt.Errorf("failed to look up message parts: %w", err)
	}
	if slices.ContainsFunc(parts, func(part *database.Message) bool { return part.PartID == metaid.ButtonPollPartID }) {
		return false, nil
	}
	pending, err := ic.loadPendingButtonPoll(ctx, card)
	if err != nil {
		return false, err
	}
	if pending == nil {
		return false, nil
	}
	if err = ic.insertButtonPollRow(ctx, pending.message()); err != nil {
		return false, fmt.Errorf("failed to save the button poll that was already sent: %w", err)
	}
	if err = ic.Bridge.DB.KV.DeleteWithError(ctx, pendingButtonPollKey(card)); err != nil {
		// The row exists now, so the stale record is never read again.
		zerolog.Ctx(ctx).Warn().Err(err).Str("message_id", string(card.ID)).Msg("Failed to delete the pending button poll record")
	}
	return true, nil
}
