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
	"fmt"
	"io"
	"net/http"
	"strings"
	"testing"

	"github.com/rs/zerolog"
	"maunium.net/go/mautrix/bridgev2"
	"maunium.net/go/mautrix/bridgev2/database"
	"maunium.net/go/mautrix/event"

	"go.mau.fi/mautrix-meta/pkg/instameow"
	"go.mau.fi/mautrix-meta/pkg/messagix/cookies"
	"go.mau.fi/mautrix-meta/pkg/messagix/types"
	"go.mau.fi/mautrix-meta/pkg/metaid"
)

func TestKeycapButton(t *testing.T) {
	follow := &metaid.PostbackButton{Title: "Following", Payload: "payload-b", CTAType: "postback"}
	maybe := &metaid.PostbackButton{Title: "Maybe later", CTAType: "quick_reply"}
	card := &database.Message{Metadata: &metaid.MessageMetadata{
		PostbackButtons: []*metaid.PostbackButton{follow}, QuickReplies: []*metaid.PostbackButton{maybe}}}
	if keycapButton(card, "1️⃣") != follow || keycapButton(card, "2⃣") != maybe {
		t.Error("keycaps must index the combined list")
	}
	for _, emoji := range []string{"3️⃣", "❤️", "🔟", "0️⃣"} {
		if keycapButton(card, emoji) != nil {
			t.Errorf("%q must not activate a button", emoji)
		}
	}
	if keycapButton(nil, "1️⃣") != nil || keycapButton(&database.Message{Metadata: &metaid.MessageMetadata{}}, "1️⃣") != nil {
		t.Error("message without buttons must not match")
	}
}

func TestSkipInstagramKeycapRemove(t *testing.T) {
	follow := &metaid.PostbackButton{Title: "Following", Payload: "payload-b", CTAType: "postback"}
	card := &database.Message{Metadata: &metaid.MessageMetadata{PostbackButtons: []*metaid.PostbackButton{follow}}}
	if !skipInstagramKeycapRemove(assertErr{}, card, "1️⃣") {
		t.Error("lookup error must skip the Instagram delete")
	}
	if !skipInstagramKeycapRemove(nil, nil, "1️⃣") {
		t.Error("missing target must skip the Instagram delete")
	}
	if !skipInstagramKeycapRemove(nil, card, "1️⃣") {
		t.Error("button keycap must skip the Instagram delete")
	}
	if skipInstagramKeycapRemove(nil, card, "3️⃣") {
		t.Error("keycap past the last button may still be a real Instagram reaction")
	}
	plain := &database.Message{Metadata: &metaid.MessageMetadata{}}
	if skipInstagramKeycapRemove(nil, plain, "1️⃣") {
		t.Error("keycap on a message without buttons may still be a real Instagram reaction")
	}
}

func TestKeycapReactionRemoveDoesNotReachInstagram(t *testing.T) {
	for _, native := range []bool{false, true} {
		for _, stored := range []bool{false, true} {
			t.Run(fmt.Sprintf("native=%t/stored=%t", native, stored), func(t *testing.T) {
				ctx := context.Background()
				f := newTextTapFixture(t, false)
				cookieJar := &cookies.Cookies{Platform: types.Instagram}
				f.ic.LoginMeta = &metaid.UserLoginMetadata{Cookies: cookieJar}
				params := instameow.ClientParams{Log: zerolog.Nop(), Cookies: cookieJar}
				if native {
					params.NativeSession = &types.InstagramNativeSession{Authorization: "test-only"}
				}
				f.ic.Client = instameow.NewClient(params)
				requests := 0
				f.ic.Client.GetHTTP().HTTP.Transport = refreshTransport(func(r *http.Request) (*http.Response, error) {
					requests++
					return &http.Response{
						StatusCode: http.StatusOK,
						Header:     http.Header{"Content-Type": []string{"application/json"}},
						Body:       io.NopCloser(strings.NewReader(`{"status":"ok"}`)),
						Request:    r,
					}, nil
				})
				if stored {
					if err := f.ic.Main.Bridge.DB.Ghost.Insert(ctx, &database.Ghost{ID: f.card.SenderID}); err != nil {
						t.Fatal(err)
					}
					meta := f.card.Metadata.(*metaid.MessageMetadata)
					meta.IGItemID, meta.IGItemType = "native-card", "text"
					if err := f.ic.Main.Bridge.DB.Message.Insert(ctx, f.card); err != nil {
						t.Fatal(err)
					}
				}
				err := f.ic.HandleMatrixReactionRemove(ctx, &bridgev2.MatrixReactionRemove{
					MatrixEventBase: bridgev2.MatrixEventBase[*event.RedactionEventContent]{Portal: f.portal},
					TargetReaction:  &database.Reaction{MessageID: f.card.ID, Emoji: "1️⃣"},
				})
				if err != nil {
					t.Errorf("removing a Matrix-only keycap returned %v, want nil", err)
				}
				if requests != 0 {
					t.Errorf("removing a Matrix-only keycap sent %d Instagram requests, want 0", requests)
				}
			})
		}
	}
}

type assertErr struct{}

func (assertErr) Error() string { return "db" }
