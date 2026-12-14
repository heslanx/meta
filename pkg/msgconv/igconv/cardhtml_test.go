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
	"context"
	"encoding/json"
	"os"
	"strings"
	"testing"

	"go.mau.fi/mautrix-meta/pkg/instameow/slidetypes"
)

func itemWithXMA(t *testing.T, raw string) *slidetypes.ThreadItem {
	t.Helper()
	var item slidetypes.ThreadItem
	if err := json.Unmarshal([]byte(`{"item_id":"1","generic_xma":`+raw+`}`), &item); err != nil {
		t.Fatal(err)
	}
	return &item
}

func TestCardHTMLFromThreadItemFlatCaption(t *testing.T) {
	raw, err := os.ReadFile("../../instameow/slidetypes/testdata/refresh_cards.json")
	if err != nil {
		t.Fatal(err)
	}
	var response slidetypes.ThreadDetailsResponse
	if err = json.Unmarshal(raw, &response); err != nil {
		t.Fatal(err)
	}
	for i, tc := range []struct {
		title, subtitle, body, button string
	}{
		{"Hey boss, want to get my fashion OS?", "A & B", "Tap below to receive the link.", "GET 💚"},
		{"The link is especially for my followers.", "", "Right after you follow me, I'll send you the link !", "Following"},
	} {
		t.Run(tc.button, func(t *testing.T) {
			item := response.Thread.Items[i]
			out := CardHTMLFromThreadItem(item, CTAOptions{})
			// The existing renderer uses literal NBSPs, equivalent to &nbsp; in HTML.
			normalized := strings.ReplaceAll(out, " ", "&nbsp;")
			for _, want := range []string{"<strong>" + tc.title + "</strong>", "<p>" + strings.ReplaceAll(tc.body, "'", "&#39;") + "</p>", "[&nbsp;" + tc.button + "&nbsp;]"} {
				if !strings.Contains(normalized, want) {
					t.Errorf("missing %q in %s", want, normalized)
				}
			}
			incoming := (&MessageConverter{}).wrapXMAWithButtons(context.Background(), &slidetypes.XMAContent{
				TitleText: tc.title, SubtitleText: tc.subtitle, CaptionBodyText: tc.body, CTAButtons: item.AllCTAButtons(),
			}, ButtonsFromItem(item))
			if incoming == nil || incoming.Content.FormattedBody != out {
				t.Errorf("rebuilt HTML differs from incoming card: %s", out)
			}
		})
	}
}

func TestCardHTMLFromThreadItemRESTCaption(t *testing.T) {
	raw, err := os.ReadFile("../../instameow/slidetypes/testdata/refresh_rest_cards.json")
	if err != nil {
		t.Fatal(err)
	}
	var response slidetypes.ThreadDetailsResponse
	if err = json.Unmarshal(raw, &response); err != nil {
		t.Fatal(err)
	}
	for i, tc := range []struct{ titleHTML, button string }{
		{"<strong>Hey boss, want to get my fashion OS?</strong>", "GET 💚"},
		{"<strong>The link is especially for my followers.\n\nRight after you follow me, I&#39;ll send you the link !</strong>", "Following"},
	} {
		t.Run(tc.button, func(t *testing.T) {
			out := CardHTMLFromThreadItem(response.Thread.Items[i], CTAOptions{})
			normalized := strings.ReplaceAll(out, " ", "&nbsp;")
			for _, want := range []string{tc.titleHTML, "[&nbsp;" + tc.button + "&nbsp;]"} {
				if !strings.Contains(normalized, want) {
					t.Errorf("missing %q in %s", want, normalized)
				}
			}
		})
	}
}

func TestCardHTMLFromThreadItemRESTMetadata(t *testing.T) {
	for _, key := range []string{
		"__typename", "xmaHeaderTitle", "xmaTitle", "xmaPreviewImage",
		"header_title_text", "header_subtitle_text", "header_icon",
		"target_id", "verified_type", "preview_layout_type", "preview_image",
		"preview_extra_urls_info", "subtitle_decoration_type", "overlay_title",
		"overlay_description", "overlay_icon_glyph", "favicon", "collapsible_id",
	} {
		t.Run(key, func(t *testing.T) {
			for _, value := range []struct{ name, raw string }{
				{"string", `"value"`}, {"number", `1`}, {"bool", `true`},
				{"object", `{"value":1}`}, {"array", `[1]`}, {"null", `null`},
			} {
				t.Run(value.name, func(t *testing.T) {
					object := strings.TrimSuffix(cardObject, "}") + `,"` + key + `":` + value.raw + `}`
					for _, raw := range []string{object, "[" + object + "]"} {
						out := CardHTMLFromThreadItem(itemWithXMA(t, raw), CTAOptions{})
						want := `<strong>Hello card</strong><div data-ig-cta="">[ Go ]</div>`
						if out != want {
							t.Errorf("got %q, want %q for %s", out, want, raw)
						}
					}
				})
			}
		})
	}
}

const cardObject = `{"title_text":"Hello card","cta_buttons":[{"cta_type":"postback","title":"Go","postback_payload":"pb-1"}]}`

func TestCardHTMLFromThreadItem(t *testing.T) {
	t.Run("object with postback", func(t *testing.T) {
		item := itemWithXMA(t, cardObject)
		if xma := XMAFromThreadItem(item); xma == nil || xma.TitleText != "Hello card" {
			t.Fatalf("bad xma: %+v", xma)
		}
		out := CardHTMLFromThreadItem(item, CTAOptions{})
		for _, want := range []string{"<strong>Hello card</strong>", `<div data-ig-cta="">`, `[` + "\u00a0" + `Go` + "\u00a0" + `]`} {
			if !strings.Contains(out, want) {
				t.Errorf("missing %q in %s", want, out)
			}
		}
	})
	t.Run("one-element array", func(t *testing.T) {
		item := itemWithXMA(t, "["+cardObject+"]")
		if xma := XMAFromThreadItem(item); xma == nil || xma.TitleText != "Hello card" {
			t.Fatalf("bad xma: %+v", xma)
		}
		if out := CardHTMLFromThreadItem(item, CTAOptions{}); !strings.Contains(out, "<strong>Hello card</strong>") || !strings.Contains(out, `[`+"\u00a0"+`Go`+"\u00a0"+`]`) {
			t.Errorf("unexpected %s", out)
		}
	})
	t.Run("URL CTAs as list", func(t *testing.T) {
		item := itemWithXMA(t, `{"title_text":"Links","cta_buttons":[`+
			`{"cta_type":"xma_web_url","action_url":"https://example.com/a","title":"A"},`+
			`{"cta_type":"xma_web_url","action_url":"https://example.com/b","title":"B"}]}`)
		out := CardHTMLFromThreadItem(item, CTAOptions{})
		want := `<a href="https://example.com/a">[` + " " + `A` + " " + `]</a><br><a href="https://example.com/b">[` + " " + `B` + " " + `]</a>`
		if !strings.Contains(out, want) || strings.Contains(out, " - ") || strings.Contains(out, "<ul>") {
			t.Errorf("unexpected %s", out)
		}
	})
	t.Run("all caption fields with REST metadata", func(t *testing.T) {
		item := itemWithXMA(t, `{"title_text":"A & B","subtitle_text":"<subtitle>","caption_body_text":"First\nSecond","eyebrow_text":"<eyebrow>","target_url":"https://example.com/card","preview_layout_type":1,"verified_type":0,"header_title_text":{"text":"Not a caption"},"cta_buttons":[{"cta_type":"postback","title":"Go","platform_token":{"postback":"fixture-go"}}]}`)
		want := `<blockquote>&lt;eyebrow&gt;</blockquote><strong>A &amp; B</strong><br>&lt;subtitle&gt;<p>First<br/>Second</p><p><a href="https://example.com/card">https://example.com/card</a></p><div data-ig-cta="">[ Go ]</div>`
		if out := CardHTMLFromThreadItem(item, CTAOptions{}); out != want {
			t.Errorf("got %q, want %q", out, want)
		}
	})
	t.Run("CTA-only postback", func(t *testing.T) {
		item := itemWithXMA(t, `{"cta_buttons":[{"cta_type":"postback","title":"Go","postback_payload":"pb-1"}]}`)
		out := CardHTMLFromThreadItem(item, CTAOptions{})
		for _, want := range []string{`<div data-ig-cta="">`, `[` + "\u00a0" + `Go` + "\u00a0" + `]`} {
			if !strings.Contains(out, want) {
				t.Errorf("missing %q in %s", want, out)
			}
		}
	})
	t.Run("CTA-only URLs", func(t *testing.T) {
		item := itemWithXMA(t, `{"cta_buttons":[{"cta_type":"xma_web_url","action_url":"https://example.com/a","title":"A"}]}`)
		out := CardHTMLFromThreadItem(item, CTAOptions{})
		if want := `<a href="https://example.com/a">[` + "\u00a0" + `A` + "\u00a0" + `]</a>`; !strings.Contains(out, want) || strings.Contains(out, " - ") || strings.Contains(out, "<ul>") {
			t.Errorf("unexpected %s", out)
		}
	})
	t.Run("nested caption takes precedence", func(t *testing.T) {
		item := itemWithXMA(t, `{"title_text":"Nested title","subtitle_text":"Nested subtitle","caption_body_text":"Nested body","cta_buttons":[{"cta_type":"postback","title":"Go","postback_payload":"pb-1"}]}`)
		item.TitleText, item.SubtitleText, item.CaptionBodyText, item.Text = "Flat title", "Flat subtitle", "Flat body", "Text"
		want := "<strong>Nested title</strong><br>Nested subtitle<p>Nested body</p>" + `<div data-ig-cta="">[ Go ]</div>`
		if out := CardHTMLFromThreadItem(item, CTAOptions{}); out != want {
			t.Errorf("got %q, want %q", out, want)
		}
	})
	t.Run("item text with nested buttons", func(t *testing.T) {
		item := itemWithXMA(t, `{"cta_buttons":[{"cta_type":"postback","title":"Go","postback_payload":"pb-1"}]}`)
		item.Text = "Hello & goodbye"
		want := "<p>Hello &amp; goodbye</p>" + `<div data-ig-cta="">[ Go ]</div>`
		if out := CardHTMLFromThreadItem(item, CTAOptions{}); out != want {
			t.Errorf("got %q, want %q", out, want)
		}
	})
	t.Run("empty", func(t *testing.T) {
		if out := CardHTMLFromThreadItem(&slidetypes.ThreadItem{}, CTAOptions{}); out != "" {
			t.Errorf("got %q", out)
		}
		if XMAFromThreadItem(nil) != nil {
			t.Error("nil item")
		}
	})
}
