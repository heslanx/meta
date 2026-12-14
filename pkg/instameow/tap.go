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
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/url"
	"strconv"

	"go.mau.fi/mautrix-meta/pkg/messagix/methods"
	"go.mau.fi/mautrix-meta/pkg/messagix/types"
	"go.mau.fi/mautrix-meta/pkg/messagix/useragent"
)

// PostbackButton is a tappable (non-link) button of a card.
type PostbackButton struct {
	Title   string
	Payload string
}

// GetCardButtons fetches the thread over the REST API and returns the postback buttons of the
// card with the given message ID (the mid.$... ID), or nil if it isn't on the first page or has none.
// The payloads aren't present in the GraphQL data that the bridge normally uses.
func (c *Client) GetCardButtons(ctx context.Context, threadID, messageID string) ([]PostbackButton, error) {
	h := c.buildAndroidHeaders()
	if c.mobileSession.Load() == nil {
		h.Set("cookie", c.cookies.String())
	}
	h.Set("user-agent", useragent.IGAndroidUserAgent)
	h.Set("x-ig-app-id", useragent.IGAndroidAppID)
	reqURL := "https://i.instagram.com/api/v1/direct_v2/threads/" + url.PathEscape(threadID) + "/"
	resp, body, err := c.http.MakeRequest(ctx, reqURL, http.MethodGet, h, nil, types.NONE)
	if err != nil {
		c.checkResponseError(err)
		return nil, fmt.Errorf("failed to fetch thread details: %w", err)
	}
	c.updateNativeSession(ctx, resp)
	var parsed struct {
		Thread struct {
			Items []struct {
				MessageID  string `json:"message_id"`
				GenericXMA []struct {
					CTAButtons []struct {
						CTAType       string `json:"cta_type"`
						Title         string `json:"title"`
						PlatformToken struct {
							Postback string `json:"postback"`
						} `json:"platform_token"`
					} `json:"cta_buttons"`
				} `json:"generic_xma"`
			} `json:"items"`
		} `json:"thread"`
	}
	if err = json.Unmarshal(body, &parsed); err != nil {
		return nil, fmt.Errorf("failed to parse thread details: %w", err)
	}
	var buttons []PostbackButton
	for _, item := range parsed.Thread.Items {
		if item.MessageID != messageID {
			continue
		}
		for _, xma := range item.GenericXMA {
			for _, cta := range xma.CTAButtons {
				if cta.CTAType == "postback" && cta.Title != "" && cta.PlatformToken.Postback != "" {
					buttons = append(buttons, PostbackButton{Title: cta.Title, Payload: cta.PlatformToken.Postback})
				}
			}
		}
	}
	return buttons, nil
}

// SendPostback taps a postback button by publishing it over mqttbypass (as in mautrix/meta#338).
// Posting to broadcast/text must not be used: it can clear the session.
func (c *Client) SendPostback(ctx context.Context, threadID string, button PostbackButton, clientContext string) error {
	if clientContext == "" {
		clientContext = strconv.FormatInt(methods.GenerateEpochID(), 10)
	}
	body, err := json.Marshal(map[string]string{
		"action":           "send_item",
		"item_type":        "text",
		"text":             button.Title,
		"send_attribution": "business_generic_template",
		"cta_type":         "postback",
		"postback_payload": button.Payload,
		"thread_id":        threadID,
		"client_context":   clientContext,
	})
	if err != nil {
		return err
	}
	return c.publishMQTTBypass(ctx, body)
}
