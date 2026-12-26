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

package instameow

import (
	"encoding/json"
	"testing"
)

func TestPlatformTokenPostback(t *testing.T) {
	tests := []struct {
		name  string
		token string
		want  string
	}{
		{
			name:  "postback string",
			token: `{"postback":"1:GT-PB:ACT::test"}`,
			want:  "1:GT-PB:ACT::test",
		},
		{
			name:  "postback object",
			token: `{"postback":{"postback_payload":"1:GT-PB:ACT::test"}}`,
			want:  "1:GT-PB:ACT::test",
		},
		{
			name:  "postback object preferred keys",
			token: `{"postback":{"payload":"payload","postback_payload":"postback_payload","token":"token","data":"data"}}`,
			want:  "postback_payload",
		},
		{
			name:  "postback object GT-PB fallback uses alphabetic key order",
			token: `{"postback":{"z":"z:GT-PB:ACT::test","a":"a:GT-PB:ACT::test"}}`,
			want:  "a:GT-PB:ACT::test",
		},
		{
			name:  "top-level postback payload fallback",
			token: `{"postback_payload":"1:GT-PB:ACT::test","payload":"fallback"}`,
			want:  "1:GT-PB:ACT::test",
		},
		{
			name:  "top-level payload fallback",
			token: `{"payload":"1:GT-PB:ACT::test"}`,
			want:  "1:GT-PB:ACT::test",
		},
		{name: "missing platform token"},
		{name: "null platform token", token: `null`},
		{name: "string platform token", token: `"unexpected"`},
		{name: "other platform token type", token: `42`},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			var raw json.RawMessage
			if tt.token != "" {
				raw = json.RawMessage(tt.token)
			}

			if got := platformTokenPostback(raw); got != tt.want {
				t.Errorf("platformTokenPostback() = %q, want %q", got, tt.want)
			}
		})
	}
}
