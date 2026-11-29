package richtext

import (
	"fmt"
	"slices"
	"strings"
	"testing"
	"unicode/utf8"

	"github.com/egoist/mygo/internal/platform"
	"github.com/egoist/mygo/ui"
)

func accessFor(t *testing.T, doc *Document, opts EditorOptions) (*ui.Tester, *view, platform.AccessNode) {
	t.Helper()
	tt := ui.NewTester(func(c *ui.Context) {
		Editor(c, doc, opts).Fill()
	}, 900, 700)
	tt.Frame()
	v := doc.laidOut()
	if v == nil {
		t.Fatal("editor view was not laid out")
	}
	var node platform.AccessNode
	v.access(&node)
	return tt, v, node
}

// referenceAccessRuns computes the exact full-document TextRuns matching the
// original paragraph-by-paragraph walk for small-document parity checks.
func referenceAccessRuns(v *view) []platform.AccessTextRun {
	var out []platform.AccessTextRun
	for start, p := range v.shown.Paragraphs() {
		font := v.paraFont(p.Style)
		at := start
		for _, r := range p.Runs {
			n := utf8.RuneCountInString(r.Text)
			s := v.look.span(r.Text, r.Attributes, p.Style)
			run := platform.AccessTextRun{
				Start: at, End: at + n,
				Family: s.Font, Size: s.Size, Weight: s.Weight,
				Italic: s.Italic, Underline: s.Underline, Strikethrough: s.Strikethrough,
				Link: r.Attributes.Link, Heading: p.Style.Heading,
			}
			if run.Family == "" && font.Family != v.base.Family {
				run.Family = font.Family
			}
			if run.Size == 0 && font.Size != v.base.Size {
				run.Size = font.Size
			}
			if run.Weight == 0 && font.Weight > 0 {
				run.Weight = font.Weight
			}
			if s.Color.A > 0 {
				run.Color = [4]uint8{s.Color.R, s.Color.G, s.Color.B, s.Color.A}
			}
			if s.Background.A > 0 {
				run.Background = [4]uint8{s.Background.R, s.Background.G, s.Background.B, s.Background.A}
			}
			if run != (platform.AccessTextRun{Start: run.Start, End: run.End}) {
				if k := len(out) - 1; k >= 0 && out[k].End == run.Start && sameFormat(out[k], run) {
					out[k].End = run.End
				} else {
					out = append(out, run)
				}
			}
			at += n
		}
	}
	return out
}

func assertAccessRunsValid(t *testing.T, value string, runs []platform.AccessTextRun) {
	t.Helper()
	valueRunes := []rune(value)
	prevEnd := 0
	for i, run := range runs {
		if run.Start < 0 || run.End <= run.Start || run.End > len(valueRunes) {
			t.Fatalf("TextRuns[%d] = [%d, %d] outside value length %d", i, run.Start, run.End, len(valueRunes))
		}
		if run.Start < prevEnd {
			t.Fatalf("TextRuns[%d] starts at %d before previous end %d", i, run.Start, prevEnd)
		}
		for pos := run.Start; pos < run.End; pos++ {
			if valueRunes[pos] == '\n' {
				t.Fatalf("TextRuns[%d] = [%d, %d] crosses newline at %d", i, run.Start, run.End, pos)
			}
		}
		prevEnd = run.End
	}
}

func TestAccessSmallDocParity(t *testing.T) {
	text := TextOf(
		Paragraph{Style: ParagraphStyle{Heading: 1}, Runs: []Run{{Text: "Heading One"}}},
		Paragraph{Style: ParagraphStyle{Heading: 1}, Runs: []Run{{Text: "Heading Two"}}},
		Paragraph{Runs: []Run{
			{Text: "Plain "},
			{Text: "bold", Attributes: Attributes{Weight: 700}},
			{Text: " and "},
			{Text: "italic", Attributes: Attributes{Italic: true}},
			{Text: " and "},
			{Text: "link", Attributes: Attributes{Link: "https://example.com"}},
			{Text: " 中文."},
		}},
		Paragraph{Style: ParagraphStyle{CodeBlock: true}, Runs: []Run{{Text: "fmt.Println(1)"}}},
	)
	doc := NewDocument(text)
	// Reversed selection (anchor > caret) must still report ordered SelStart..SelEnd.
	doc.SetSelection(25, 12)
	tt, v, node := accessFor(t, doc, EditorOptions{Label: "Notes"})

	info, ok := tt.Access("Notes")
	if !ok {
		t.Fatal("Notes not found in access tree")
	}
	if info.Value != text.String() || node.Value != text.String() {
		t.Fatalf("small doc value mismatch: got %q, want %q", node.Value, text.String())
	}
	if node.SelStart != 12 || node.SelEnd != 25 {
		t.Fatalf("reversed selection = [%d, %d], want [12, 25]", node.SelStart, node.SelEnd)
	}
	if node.States&platform.AccessMultiline == 0 {
		t.Fatal("expected AccessMultiline state")
	}
	if node.States&platform.AccessReadOnly != 0 {
		t.Fatal("unexpected AccessReadOnly state on editable editor")
	}
	if node.Placeholder != "" {
		t.Fatalf("unexpected placeholder %q on non-empty doc", node.Placeholder)
	}

	wantRuns := referenceAccessRuns(v)
	if !slices.Equal(node.TextRuns, wantRuns) {
		t.Fatalf("small doc TextRuns mismatch:\ngot:  %+v\nwant: %+v", node.TextRuns, wantRuns)
	}
	assertAccessRunsValid(t, node.Value, node.TextRuns)

	// Adjacent identical headings must not merge across the separating newline.
	h1Len := utf8.RuneCountInString("Heading One")
	h2Start := h1Len + 1
	h2Len := utf8.RuneCountInString("Heading Two")
	if len(node.TextRuns) < 2 ||
		node.TextRuns[0].Start != 0 || node.TextRuns[0].End != h1Len ||
		node.TextRuns[1].Start != h2Start || node.TextRuns[1].End != h2Start+h2Len {
		t.Fatalf("adjacent headings merged or crossed newline: %+v", node.TextRuns)
	}
}

func TestAccessEmptyPlaceholderAndReadOnly(t *testing.T) {
	doc := NewDocument(Text{})
	_, _, node := accessFor(t, doc, EditorOptions{
		Label:       "Empty",
		Placeholder: "Write a note",
		ReadOnly:    true,
	})
	if node.Value != "" {
		t.Fatalf("empty doc value = %q, want empty", node.Value)
	}
	if node.Placeholder != "Write a note" {
		t.Fatalf("placeholder = %q, want %q", node.Placeholder, "Write a note")
	}
	if node.States&platform.AccessMultiline == 0 || node.States&platform.AccessReadOnly == 0 {
		t.Fatalf("states = %v, want multiline and readonly", node.States)
	}
	if node.SelStart != 0 || node.SelEnd != 0 {
		t.Fatalf("empty selection = [%d, %d], want [0, 0]", node.SelStart, node.SelEnd)
	}
	if len(node.TextRuns) != 0 {
		t.Fatalf("empty doc TextRuns = %+v, want empty", node.TextRuns)
	}
}

func TestAccessLargeMultiParagraphDoc(t *testing.T) {
	// Over both thresholds: >512 paragraphs and >64k runes.
	doc := NewDocument(longText(2000))
	if doc.Text().ParagraphCount() <= accessFullParagraphs || doc.Text().Len() <= accessFullRunes {
		t.Fatalf("test doc does not exceed large thresholds: paras=%d runes=%d",
			doc.Text().ParagraphCount(), doc.Text().Len())
	}

	// Start at paragraph 0: visible paragraphs below paragraph 0 must be included.
	doc.SetSelection(0, 0)
	tt, v, topNode := accessFor(t, doc, EditorOptions{Label: "Large Notes"})
	if !strings.Contains(topNode.Value, "Paragraph 0 has bold words") {
		t.Fatalf("top window missing paragraph 0: %q", topNode.Value[:min(len(topNode.Value), 120)])
	}
	if !strings.Contains(topNode.Value, "Paragraph 1 has bold words") {
		t.Fatalf("top window dropped visible paragraphs below caret: %q", topNode.Value[:min(len(topNode.Value), 120)])
	}
	topRunes := utf8.RuneCountInString(topNode.Value)
	if topRunes == 0 || topRunes > accessWindowRunes {
		t.Fatalf("top window runes = %d, want in (0, %d]", topRunes, accessWindowRunes)
	}
	if len(topNode.TextRuns) == 0 {
		t.Fatal("top window omitted TextRuns")
	}
	assertAccessRunsValid(t, topNode.Value, topNode.TextRuns)

	// Move to middle with a selection inside one paragraph.
	midPara := 1000
	midStart := doc.Text().paraStart(midPara)
	selA, selB := midStart+15, midStart+30
	doc.SetSelection(selB, selA) // reversed selection
	tt.Frame()

	var midNode platform.AccessNode
	v.access(&midNode)
	midRunes := utf8.RuneCountInString(midNode.Value)
	if midRunes == 0 || midRunes > accessWindowRunes {
		t.Fatalf("mid window runes = %d, want in (0, %d]", midRunes, accessWindowRunes)
	}
	wantTag := fmt.Sprintf("Paragraph %d has ", midPara)
	if !strings.Contains(midNode.Value, wantTag) {
		t.Fatalf("mid window does not cover caret paragraph %d", midPara)
	}
	selected := string([]rune(midNode.Value)[midNode.SelStart:midNode.SelEnd])
	wantSelected := doc.Text().Slice(selA, selB).String()
	if selected != wantSelected {
		t.Fatalf("remapped selection text = %q [%d:%d], want %q", selected, midNode.SelStart, midNode.SelEnd, wantSelected)
	}
	assertAccessRunsValid(t, midNode.Value, midNode.TextRuns)

	// Verify window-local TextRuns include links and bold/italic runs from the window.
	var hasBold, hasItalic, hasLink bool
	for _, r := range midNode.TextRuns {
		if r.Weight >= 700 {
			hasBold = true
		}
		if r.Italic {
			hasItalic = true
		}
		if r.Link == "https://example.com" {
			hasLink = true
		}
	}
	if !hasBold || !hasItalic || !hasLink {
		t.Fatalf("window TextRuns missing expected styles: bold=%v italic=%v link=%v", hasBold, hasItalic, hasLink)
	}

	// Selection extending far outside the window must clamp cleanly to [0, windowLen].
	doc.SetSelection(0, doc.Text().Len())
	tt.Frame()
	var fullSelNode platform.AccessNode
	v.access(&fullSelNode)
	fullSelRunes := utf8.RuneCountInString(fullSelNode.Value)
	if fullSelNode.SelStart != 0 || fullSelNode.SelEnd != fullSelRunes {
		t.Fatalf("clamped full selection = [%d, %d], want [0, %d]", fullSelNode.SelStart, fullSelNode.SelEnd, fullSelRunes)
	}

	// Accessible tree value through ui.Tester matches the bounded window.
	info, ok := tt.Access("Large Notes")
	if !ok {
		t.Fatal("Large Notes missing from access tree")
	}
	if utf8.RuneCountInString(info.Value) > accessWindowRunes {
		t.Fatalf("tester access value runes = %d, want <= %d", utf8.RuneCountInString(info.Value), accessWindowRunes)
	}
}

func TestAccessLargeDocAdjacentHeadingsNeverMerge(t *testing.T) {
	paras := make([]Paragraph, accessFullParagraphs+50)
	for i := range paras {
		paras[i] = Paragraph{
			Style: ParagraphStyle{Heading: 2},
			Runs:  []Run{{Text: fmt.Sprintf("Section %d", i)}},
		}
	}
	doc := NewDocument(TextOf(paras...))
	doc.SetSelection(0, 0)
	_, _, node := accessFor(t, doc, EditorOptions{Label: "Headings"})
	assertAccessRunsValid(t, node.Value, node.TextRuns)
	if len(node.TextRuns) < 2 {
		t.Fatalf("expected separate runs for adjacent headings, got %+v", node.TextRuns)
	}
	s0 := utf8.RuneCountInString("Section 0")
	s1 := utf8.RuneCountInString("Section 1")
	if node.TextRuns[0].Start != 0 || node.TextRuns[0].End != s0 ||
		node.TextRuns[1].Start != s0+1 || node.TextRuns[1].End != s0+1+s1 {
		t.Fatalf("large doc adjacent headings merged or offset wrong: %+v", node.TextRuns[:2])
	}
}

func TestAccessSingleMegaParagraph(t *testing.T) {
	// Build a single >64k-rune paragraph containing multi-byte UTF-8 and styled runs.
	var runs []Run
	const repeat = 4000
	for i := range repeat {
		runs = append(runs,
			Run{Text: "前文 "},
			Run{Text: fmt.Sprintf("粗体%d", i), Attributes: Attributes{Weight: 700}},
			Run{Text: " 中间 "},
			Run{Text: "链接", Attributes: Attributes{Link: "https://example.com"}},
			Run{Text: " 结尾。"},
		)
	}
	text := TextOf(Paragraph{Runs: runs})
	if text.ParagraphCount() != 1 || text.Len() <= accessFullRunes {
		t.Fatalf("unexpected mega-paragraph shape: paras=%d runes=%d", text.ParagraphCount(), text.Len())
	}

	doc := NewDocument(text)
	mid := text.Len() / 2
	selA, selB := mid-12, mid+18
	doc.SetSelection(selA, selB)
	tt, v, node := accessFor(t, doc, EditorOptions{Label: "Mega"})

	if !utf8.ValidString(node.Value) {
		t.Fatal("mega-paragraph window is not valid UTF-8")
	}
	windowRunes := utf8.RuneCountInString(node.Value)
	if windowRunes != accessParaRunes {
		t.Fatalf("mega-paragraph window runes = %d, want %d", windowRunes, accessParaRunes)
	}
	selected := string([]rune(node.Value)[node.SelStart:node.SelEnd])
	wantSelected := text.Slice(selA, selB).String()
	if selected != wantSelected {
		t.Fatalf("mega-paragraph remapped selection = %q [%d:%d], want %q", selected, node.SelStart, node.SelEnd, wantSelected)
	}
	assertAccessRunsValid(t, node.Value, node.TextRuns)

	// Verify exact TextRuns against the underlying slice around the caret.
	winStart, winEnd := v.accessParaWindow(0, v.caret)
	if winEnd-winStart != accessParaRunes {
		t.Fatalf("accessParaWindow = [%d, %d], want len %d", winStart, winEnd, accessParaRunes)
	}
	if got := text.Slice(winStart, winEnd).String(); got != node.Value {
		t.Fatal("mega-paragraph window text does not match Slice(winStart, winEnd)")
	}
	var checkedBold, checkedLink bool
	valueRunes := []rune(node.Value)
	for _, r := range node.TextRuns {
		sub := string(valueRunes[r.Start:r.End])
		if r.Weight >= 700 && strings.Contains(sub, "粗体") {
			checkedBold = true
		}
		if r.Link == "https://example.com" && sub == "链接" {
			checkedLink = true
		}
	}
	if !checkedBold || !checkedLink {
		t.Fatalf("mega-paragraph TextRuns did not align with styled UTF-8 runs: bold=%v link=%v", checkedBold, checkedLink)
	}

	// Caret near the end of the mega-paragraph clamps to the trailing 4096 runes.
	doc.SetSelection(text.Len()-5, text.Len()-1)
	tt.Frame()
	var endNode platform.AccessNode
	v.access(&endNode)
	if utf8.RuneCountInString(endNode.Value) != accessParaRunes {
		t.Fatalf("end window runes = %d, want %d", utf8.RuneCountInString(endNode.Value), accessParaRunes)
	}
	endSel := string([]rune(endNode.Value)[endNode.SelStart:endNode.SelEnd])
	if want := text.Slice(text.Len()-5, text.Len()-1).String(); endSel != want {
		t.Fatalf("end remapped selection = %q, want %q", endSel, want)
	}
	assertAccessRunsValid(t, endNode.Value, endNode.TextRuns)

	// Selection starting before the window and ending at the centered caret
	// clamps SelStart to 0 while keeping SelEnd at the caret's window offset.
	doc.SetSelection(mid-accessParaRunes, mid+accessParaRunes)
	tt.Frame()
	var wideNode platform.AccessNode
	v.access(&wideNode)
	if wideNode.SelStart != 0 || wideNode.SelEnd != accessParaRunes/2 {
		t.Fatalf("wide selection clamp = [%d, %d], want [0, %d]", wideNode.SelStart, wideNode.SelEnd, accessParaRunes/2)
	}

	// Reversed selection with caret before the start and anchor past the end
	// clamps SelEnd to the window length while keeping SelStart at the caret.
	doc.SetSelection(mid+accessParaRunes, mid-accessParaRunes)
	tt.Frame()
	var revWideNode platform.AccessNode
	v.access(&revWideNode)
	if revWideNode.SelStart != accessParaRunes/2 || revWideNode.SelEnd != accessParaRunes {
		t.Fatalf("reversed wide selection clamp = [%d, %d], want [%d, %d]", revWideNode.SelStart, revWideNode.SelEnd, accessParaRunes/2, accessParaRunes)
	}

	// Selection spanning the whole mega-paragraph with caret at the end clamps to [0, accessParaRunes].
	doc.SetSelection(0, text.Len())
	tt.Frame()
	var allNode platform.AccessNode
	v.access(&allNode)
	if allNode.SelStart != 0 || allNode.SelEnd != accessParaRunes {
		t.Fatalf("full mega-paragraph selection clamp = [%d, %d], want [0, %d]", allNode.SelStart, allNode.SelEnd, accessParaRunes)
	}
}

func TestAccessLargeDocWindowCapAndEdgeCases(t *testing.T) {
	// 200 paragraphs of 1500 runes each (>64k runes total, <=512 paragraphs),
	// where a 17-paragraph window (visible + margin) exceeds accessWindowRunes (16384).
	body := strings.Repeat("word ", 300) // 1500 runes
	paras := make([]Paragraph, 200)
	for i := range paras {
		paras[i] = Paragraph{
			Runs: []Run{
				{Text: fmt.Sprintf("P%03d ", i), Attributes: Attributes{Weight: 700}},
				{Text: body},
			},
		}
	}
	doc := NewDocument(TextOf(paras...))
	if doc.Text().ParagraphCount() > accessFullParagraphs || doc.Text().Len() <= accessFullRunes {
		t.Fatalf("unexpected shape: paras=%d runes=%d", doc.Text().ParagraphCount(), doc.Text().Len())
	}

	midStart := doc.Text().paraStart(100)
	doc.SetSelection(midStart+5, midStart+20)
	tt, v, node := accessFor(t, doc, EditorOptions{Label: "Capped"})
	windowRunes := utf8.RuneCountInString(node.Value)
	if windowRunes == 0 || windowRunes > accessWindowRunes {
		t.Fatalf("window runes = %d, want in (0, %d]", windowRunes, accessWindowRunes)
	}
	selected := string([]rune(node.Value)[node.SelStart:node.SelEnd])
	if want := doc.Text().Slice(midStart+5, midStart+20).String(); selected != want {
		t.Fatalf("capped window selection = %q, want %q", selected, want)
	}
	assertAccessRunsValid(t, node.Value, node.TextRuns)

	// Scroll far away from the caret so the selection lies outside the viewport window.
	doc.SetSelection(5, 15)
	tt.Frame()
	doc.ScrollToParagraph(150, ui.ScrollStart)
	tt.Frame()
	var scrolledNode platform.AccessNode
	v.access(&scrolledNode)
	if scrolledNode.SelStart != 0 || scrolledNode.SelEnd != 0 {
		t.Fatalf("selection before scrolled window = [%d, %d], want [0, 0]", scrolledNode.SelStart, scrolledNode.SelEnd)
	}
	assertAccessRunsValid(t, scrolledNode.Value, scrolledNode.TextRuns)

	// Caret far past the scrolled window clamps to [windowLen, windowLen].
	endPos := doc.Text().Len()
	doc.SetSelection(endPos-10, endPos)
	tt.Frame()
	doc.ScrollToParagraph(10, ui.ScrollStart)
	tt.Frame()
	var afterNode platform.AccessNode
	v.access(&afterNode)
	afterLen := utf8.RuneCountInString(afterNode.Value)
	if afterNode.SelStart != afterLen || afterNode.SelEnd != afterLen {
		t.Fatalf("selection after scrolled window = [%d, %d], want [%d, %d]", afterNode.SelStart, afterNode.SelEnd, afterLen, afterLen)
	}
	assertAccessRunsValid(t, afterNode.Value, afterNode.TextRuns)
}

func TestAccessLargeDocEmptyParagraphs(t *testing.T) {
	// Document with >512 empty paragraphs triggers windowing while every
	// paragraph has 0 runes (only newlines in the rope).
	doc := NewDocument(NewText(strings.Repeat("\n", accessFullParagraphs+20)))
	doc.SetSelection(0, 0)
	_, _, node := accessFor(t, doc, EditorOptions{Label: "Blanks"})
	windowRunes := utf8.RuneCountInString(node.Value)
	if windowRunes == 0 || windowRunes > accessWindowRunes {
		t.Fatalf("blank large doc window runes = %d, want in (0, %d]", windowRunes, accessWindowRunes)
	}
	if node.SelStart < 0 || node.SelEnd < node.SelStart || node.SelEnd > windowRunes {
		t.Fatalf("blank large doc selection = [%d, %d] outside %d", node.SelStart, node.SelEnd, windowRunes)
	}
	if len(node.TextRuns) != 0 {
		t.Fatalf("blank large doc unexpected TextRuns: %+v", node.TextRuns)
	}
}

func TestAccessMegaParaAboveVisibleCaret(t *testing.T) {
	megaRunes := strings.Repeat("mega ", 4000) // 20000 runes (> accessParaRunes)
	filler := strings.Repeat("fill ", 100)     // 500 runes
	paras := make([]Paragraph, 0, 120)
	paras = append(paras,
		Paragraph{Runs: []Run{
			{Text: "MegaLead ", Attributes: Attributes{Weight: 700}},
			{Text: megaRunes},
		}},
		Paragraph{Runs: []Run{
			{Text: "Target ", Attributes: Attributes{Weight: 700}},
			{Text: "visible caret paragraph with "},
			{Text: "a link", Attributes: Attributes{Link: "https://example.com"}},
			{Text: "."},
		}},
	)
	for i := range 118 {
		paras = append(paras, Paragraph{
			Runs: []Run{{Text: fmt.Sprintf("Tail %03d %s", i, filler)}},
		})
	}
	doc := NewDocument(TextOf(paras...))
	if doc.Text().Len() <= accessFullRunes {
		t.Fatalf("expected large doc (>%d runes), got %d", accessFullRunes, doc.Text().Len())
	}

	caretPara := 1
	targetStart := doc.Text().paraStart(caretPara)
	selA, selB := targetStart+7, targetStart+20
	doc.SetSelection(selA, selB)
	_, v, _ := accessFor(t, doc, EditorOptions{Label: "MegaAbove"})

	// Place the viewport near the bottom of the mega-paragraph so both
	// paragraph 0 (mega) and paragraph 1 (caret) are visible (from=0 < caretPara <= to).
	v.first, v.last = 0, 2
	if v.para(v.first).n <= accessParaRunes {
		t.Fatalf("expected paragraph 0 to exceed %d runes, got %d", accessParaRunes, v.para(v.first).n)
	}
	if !(v.first < caretPara && caretPara <= v.last) {
		t.Fatalf("expected from (%d) < caretPara (%d) <= to (%d)", v.first, caretPara, v.last)
	}
	var node platform.AccessNode
	v.access(&node)
	windowRunes := utf8.RuneCountInString(node.Value)
	if windowRunes == 0 || windowRunes > accessWindowRunes {
		t.Fatalf("window runes = %d, want in (0, %d]", windowRunes, accessWindowRunes)
	}
	if node.SelStart < 0 || node.SelEnd <= node.SelStart || node.SelEnd > windowRunes {
		t.Fatalf("selection = [%d, %d] outside window len %d", node.SelStart, node.SelEnd, windowRunes)
	}
	selected := string([]rune(node.Value)[node.SelStart:node.SelEnd])
	want := doc.Text().Slice(selA, selB).String()
	if selected != want {
		t.Fatalf("remapped selection = %q [%d:%d], want %q", selected, node.SelStart, node.SelEnd, want)
	}
	assertAccessRunsValid(t, node.Value, node.TextRuns)
}

func TestAccessDefaultBranchShiftsToVisibleCaret(t *testing.T) {
	// Normal paragraphs (<= accessParaRunes each) whose combined visible span
	// exceeds accessWindowRunes so the default branch must shift start toward
	// the visible caret instead of dropping it past start+accessWindowRunes.
	body := strings.Repeat("abcd ", 600) // 3000 runes (<= accessParaRunes)
	paras := make([]Paragraph, 30)
	for i := range paras {
		paras[i] = Paragraph{
			Runs: []Run{
				{Text: fmt.Sprintf("P%02d ", i), Attributes: Attributes{Weight: 700}},
				{Text: body},
			},
		}
	}
	doc := NewDocument(TextOf(paras...))
	if doc.Text().Len() <= accessFullRunes {
		t.Fatalf("expected large doc (>%d runes), got %d", accessFullRunes, doc.Text().Len())
	}

	caretPara := 18
	paraStart := doc.Text().paraStart(caretPara)
	selA, selB := paraStart+4, paraStart+24
	doc.SetSelection(selA, selB)
	_, v, _ := accessFor(t, doc, EditorOptions{Label: "ShiftCaret"})

	// Make paragraphs 8..18 visible so start (after backward margin to 0) is
	// more than accessWindowRunes before v.caret while caretInView is true.
	v.first, v.last = 8, 18
	if v.caret < v.shown.paraStart(0)+accessWindowRunes {
		t.Fatalf("test setup error: caret %d must be >= %d", v.caret, accessWindowRunes)
	}
	var node platform.AccessNode
	v.access(&node)
	windowRunes := utf8.RuneCountInString(node.Value)
	if windowRunes == 0 || windowRunes > accessWindowRunes {
		t.Fatalf("window runes = %d, want in (0, %d]", windowRunes, accessWindowRunes)
	}
	if node.SelStart < 0 || node.SelEnd <= node.SelStart || node.SelEnd > windowRunes {
		t.Fatalf("selection = [%d, %d] outside window len %d", node.SelStart, node.SelEnd, windowRunes)
	}
	selected := string([]rune(node.Value)[node.SelStart:node.SelEnd])
	want := doc.Text().Slice(selA, selB).String()
	if selected != want {
		t.Fatalf("shifted selection = %q [%d:%d], want %q", selected, node.SelStart, node.SelEnd, want)
	}
	if !strings.Contains(node.Value, fmt.Sprintf("P%02d ", caretPara)) {
		t.Fatalf("shifted window does not contain caret paragraph P%02d", caretPara)
	}
	assertAccessRunsValid(t, node.Value, node.TextRuns)
}

func TestAccessRunsBoundarySlices(t *testing.T) {
	// Exercise accessRuns directly across multi-byte UTF-8, empty paragraphs,
	// mid-paragraph starts, and starts/ends landing on paragraph-ending newlines.
	text := TextOf(
		Paragraph{Style: ParagraphStyle{Heading: 1}, Runs: []Run{
			{Text: "甲乙丙", Attributes: Attributes{Tag: "t0"}},
			{Text: "😀粗体", Attributes: Attributes{Weight: 700, Tag: "t1"}},
			{Text: "结尾", Attributes: Attributes{Tag: "t2"}},
		}},
		Paragraph{},
		Paragraph{Runs: []Run{
			{Text: "前段", Attributes: Attributes{Tag: "t3"}},
			{Text: "斜体字", Attributes: Attributes{Italic: true, Tag: "t4"}},
			{Text: "链接", Attributes: Attributes{Link: "https://example.com", Tag: "t5"}},
		}},
		Paragraph{},
		Paragraph{Style: ParagraphStyle{CodeBlock: true}, Runs: []Run{
			{Text: "中文代码😀", Attributes: Attributes{Tag: "t6"}},
		}},
	)
	tagStyle := func(_ string, s *ui.Span) {
		if strings.ContainsRune(s.Text, '😀') {
			s.Underline = true
		}
		if strings.Contains(s.Text, "斜体") {
			s.Strikethrough = true
		}
		if strings.Contains(s.Text, "中文") {
			s.Italic = true
		}
	}
	doc := NewDocument(text)
	_, v, _ := accessFor(t, doc, EditorOptions{Label: "Boundaries", TagStyle: tagStyle})

	total := text.Len()
	p0End := text.paraStart(0) + v.para(0).n // newline after para 0
	p1Start := text.paraStart(1)             // empty para 1 (newline)
	p2Start := text.paraStart(2)
	p2End := p2Start + v.para(2).n // newline after para 2
	p3Start := text.paraStart(3)   // empty para 3 (newline)
	p4Start := text.paraStart(4)

	cases := []struct {
		name     string
		from, to int
	}{
		{"full", 0, total},
		{"mid_utf8_to_end", 4, total},
		{"start_on_p0_newline", p0End, total},
		{"only_p0_newline", p0End, p0End + 1},
		{"start_on_empty_para", p1Start, total},
		{"empty_para_only", p1Start, p1Start + 1},
		{"mid_p0_to_p2_newline", 2, p2End + 1},
		{"start_on_p2_newline_through_empty", p2End, total},
		{"start_on_p3_empty_to_mid_p4", p3Start, p4Start + 3},
		{"mid_p4_utf8_only", p4Start + 2, total},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			got := v.accessRuns(nil, tc.from, tc.to)
			subText := text.Slice(tc.from, tc.to)
			assertAccessRunsValid(t, subText.String(), got)

			subDoc := NewDocument(subText)
			_, subView, _ := accessFor(t, subDoc, EditorOptions{Label: "Sub", TagStyle: tagStyle})
			want := referenceAccessRuns(subView)
			if !slices.Equal(got, want) {
				t.Fatalf("accessRuns(%d, %d) mismatch:\ngot:  %+v\nwant: %+v", tc.from, tc.to, got, want)
			}
		})
	}
}
