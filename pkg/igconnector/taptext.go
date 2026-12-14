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
	"strconv"
	"strings"
	"time"

	"github.com/rs/zerolog"
	"maunium.net/go/mautrix/bridgev2"
	"maunium.net/go/mautrix/bridgev2/networkid"
	"maunium.net/go/mautrix/event"

	"go.mau.fi/mautrix-meta/pkg/instameow"
	"go.mau.fi/mautrix-meta/pkg/instameow/slidetypes"
	"go.mau.fi/mautrix-meta/pkg/metaid"
)

// handleButtonTap taps a card button instead of sending a text message, but only if the user
// replied to a card with exactly a button's number (1-based) or title. Anything else (including
// any failure to look the card up) is sent as a normal message.
func (ic *IGClient) handleButtonTap(ctx context.Context, msg *bridgev2.MatrixMessage) (*bridgev2.MatrixMessageResponse, bool, error) {
	text := strings.TrimSpace(msg.Content.Body)
	if msg.OrigSender != nil || msg.ReplyTo == nil || msg.Content.MsgType != event.MsgText || text == "" || len(text) > 256 {
		return nil, false, nil
	}
	card, ok := metaid.ParseMessageID(msg.ReplyTo.ID).(metaid.ParsedFBMessageID)
	if !ok {
		return nil, false, nil
	}
	meta, err := ic.ensureIGID(ctx, msg.Portal)
	if err != nil {
		return nil, false, nil
	}
	buttons, err := ic.Client.GetCardButtons(ctx, meta.IGID, card.ID)
	if err != nil {
		zerolog.Ctx(ctx).Warn().Err(err).Msg("Failed to look up buttons of replied message")
		return nil, false, nil
	}
	button := matchButton(buttons, text)
	if button == nil {
		return nil, false, nil
	}
	otid := strconv.FormatInt(getOTID(msg.InputTransactionID), 10)
	txnID := networkid.TransactionID(otid)
	ic.tapOTIDs.Add(otid)
	time.AfterFunc(2*time.Minute, func() { ic.tapOTIDs.Remove(otid) })
	// The real message ID is only known from the echo, which is matched to this event by transaction ID.
	msg.AddPendingToSave(nil, txnID, nil)
	if err = ic.Client.SendPostback(ctx, meta.IGID, *button, otid); err != nil {
		msg.RemovePending(txnID)
		ic.tapOTIDs.Remove(otid)
		return nil, true, wrapInstagramError(err)
	}
	zerolog.Ctx(ctx).Debug().Msg("Sent Matrix reply as a button tap")
	return &bridgev2.MatrixMessageResponse{Pending: true}, true, nil
}

// matchButton returns the button selected by its canonical 1-based number, or else by its exact
// title if exactly one button has that title.
func matchButton(buttons []instameow.PostbackButton, text string) *instameow.PostbackButton {
	for i := range buttons {
		if text == strconv.Itoa(i+1) {
			return &buttons[i]
		}
	}
	var found *instameow.PostbackButton
	for i := range buttons {
		if buttons[i].Title == text {
			if found != nil {
				return nil
			}
			found = &buttons[i]
		}
	}
	return found
}

// tapTransactionID returns the transaction ID for the echo of a tap sent from Matrix, or "".
func (ic *IGClient) tapTransactionID(msg *slidetypes.Message) networkid.TransactionID {
	if msg == nil || !ic.tapOTIDs.Has(msg.OfflineThreadingID) {
		return ""
	}
	ic.tapOTIDs.Remove(msg.OfflineThreadingID)
	return networkid.TransactionID(msg.OfflineThreadingID)
}
