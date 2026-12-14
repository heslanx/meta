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

package igconv

import (
	"maunium.net/go/mautrix/bridgev2"
	"maunium.net/go/mautrix/bridgev2/networkid"
	"maunium.net/go/mautrix/event"

	"go.mau.fi/mautrix-meta/pkg/instameow/slidetypes"
)

// ButtonPollPartID is the part ID of the Matrix-only poll that mirrors the buttons of a card.
// Voting on it taps the button; the vote is never sent to Instagram as a poll vote.
const ButtonPollPartID = networkid.PartID("buttonpoll")

const buttonPollQuestion = "Click a button"

// buttonPollPart returns a poll with one answer per button of the card, or nil if it has none.
// The answer ID is the title, which is also how the tap finds the button payload.
func buttonPollPart(xma *slidetypes.XMAContent) *bridgev2.ConvertedMessagePart {
	if xma == nil {
		return nil
	}
	var answers []event.PollOption
	seen := map[string]bool{}
	for _, title := range xmaButtonTitles(xma.CTAButtons) {
		if !seen[title] {
			seen[title] = true
			answers = append(answers, event.PollOption{ID: title, MSC1767Message: event.MSC1767Message{Text: title}})
		}
	}
	if len(answers) == 0 {
		return nil
	}
	return &bridgev2.ConvertedMessagePart{
		ID:   ButtonPollPartID,
		Type: event.EventUnstablePollStart,
		Content: &event.MessageEventContent{
			MsgType: event.MsgText,
			Body:    buttonPollQuestion,
		},
		Extra: map[string]any{
			"org.matrix.msc1767.message": []event.ExtensibleText{{MimeType: "text/plain", Body: buttonPollQuestion}},
			"org.matrix.msc3381.poll.start": event.PollStart{
				Kind:          "org.matrix.msc3381.poll.disclosed",
				MaxSelections: 1,
				Question:      event.MSC1767Message{Text: buttonPollQuestion},
				Answers:       answers,
			},
		},
	}
}
