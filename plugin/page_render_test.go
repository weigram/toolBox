package plugin

import (
	"testing"

	"github.com/egoist/mygo/ui"
)

// TestRenderPageDrawsTitleAndCards checks a Page becomes a UI tree: its title
// and a card's title reach the frame.
func TestRenderPageDrawsTitleAndCards(t *testing.T) {
	h := &Host{}
	page := &Page{
		Title: "Hello",
		Sections: []Section{{
			Title: "Get started",
			Cards: []Card{{Title: "Discover", Subtitle: "Cards here"}},
		}},
	}
	tester := ui.NewTester(func(c *ui.Context) {
		ui.Column(c).Fill().Children(func() {
			RenderPage(c, h, page)
		})
	}, 800, 600)
	tester.Frame()
	if !tester.HasText("Hello") {
		t.Errorf("title not drawn; texts = %v", tester.Texts())
	}
	if !tester.HasText("Discover") {
		t.Errorf("card title not drawn; texts = %v", tester.Texts())
	}
}
