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
	"errors"
	"strconv"
	"strings"
	"time"

	"maunium.net/go/mautrix/bridgev2"
	"maunium.net/go/mautrix/bridgev2/database"
	"maunium.net/go/mautrix/bridgev2/networkid"

	"go.mau.fi/mautrix-meta/pkg/instameow"
	"go.mau.fi/mautrix-meta/pkg/metaid"
	"go.mau.fi/mautrix-meta/pkg/msgconv/igconv"
)

var _ bridgev2.PollHandlingNetworkAPI = (*IGClient)(nil)

// buttonVotePartPrefix starts the part ID of the row that records a vote on a button poll.
const buttonVotePartPrefix = "buttonvote:"

// isMatrixOnlyButtonPart reports whether the message is a button poll or a vote on one. They
// share the ID of the card, so removing them must not touch the card on Instagram.
func isMatrixOnlyButtonPart(msg *database.Message) bool {
	return msg.PartID == igconv.ButtonPollPartID || strings.HasPrefix(string(msg.PartID), buttonVotePartPrefix)
}

func (ic *IGClient) HandleMatrixPollStart(context.Context, *bridgev2.MatrixPollStart) (*bridgev2.MatrixMessageResponse, error) {
	return nil, errors.New("polls started in this room aren't bridged to Instagram")
}

// HandleMatrixPollVote taps the button that was voted for on a button poll.
func (ic *IGClient) HandleMatrixPollVote(ctx context.Context, msg *bridgev2.MatrixPollVote) (*bridgev2.MatrixMessageResponse, error) {
	card, ok := metaid.ParseMessageID(msg.VoteTo.ID).(metaid.ParsedFBMessageID)
	if msg.VoteTo.PartID != igconv.ButtonPollPartID || !ok || len(msg.Content.Response.Answers) != 1 {
		return nil, errors.New("only votes on button polls are sent to Instagram")
	}
	meta, err := ic.ensureIGID(ctx, msg.Portal)
	if err != nil {
		return nil, err
	}
	all, err := ic.Client.GetCardButtons(ctx, meta.IGID, card.ID)
	if err != nil {
		return nil, wrapInstagramError(err)
	}
	var buttons []instameow.PostbackButton
	for _, button := range all {
		if button.Title == msg.Content.Response.Answers[0] {
			buttons = append(buttons, button)
		}
	}
	if len(buttons) != 1 {
		return nil, errors.New("couldn't find exactly one button with that title on Instagram")
	}
	otid := strconv.FormatInt(getOTID(msg.InputTransactionID), 10)
	if err = ic.Client.SendPostback(ctx, meta.IGID, buttons[0], otid); err != nil {
		return nil, wrapInstagramError(err)
	}
	return &bridgev2.MatrixMessageResponse{DB: &database.Message{
		ID:        msg.VoteTo.ID,
		PartID:    networkid.PartID(buttonVotePartPrefix + otid),
		SenderID:  networkid.UserID(ic.UserLogin.ID),
		Metadata:  &metaid.MessageMetadata{},
		Timestamp: time.Now(),
	}}, nil
}
