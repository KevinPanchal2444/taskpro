package imports

import (
	"strings"
	"testing"
)

func TestWiki(t *testing.T) {
	for _, c := range []struct{ from, want, unknown string }{
		{"Plain text", "Plain text", ""},
		{"One line\r\nand another\n\nA new paragraph", "One line\\\nand another\n\nA new paragraph", ""},
		{"h1. Title\nText\nh3. *Bold* one", "# Title\n\nText\n\n### **Bold** one", ""},
		{"*bold* _italic_ -gone- +under+ ^up^ ~down~ {{mono}} ??said??", "**bold** *italic* ~~gone~~ under up down `mono` *said*", ""},
		{"*bold with _italic_ inside*, (*x*).", "**bold with *italic* inside**, (**x**).", ""},
		{"2*3*4, a-b-c, snake_case_name, 5 * 6 * 7, - not a mark -", `2\*3\*4, a-b-c, snake_case_name, 5 \* 6 \* 7, - not a mark -`, ""},
		{"_private and __init__", `\_private and \_\_init\_\_`, ""},
		{"* one\n** two\n*** three\n* four", "- one\n  - two\n    - three\n- four", ""},
		{"# one\n## two\n# three\n#* dot", "1. one\n   1. two\n1. three\n   - dot", ""},
		{"- one\n- two\nstill two", "- one\n- two\\\n  still two", ""},
		{"*** begins deep\n* then not", "- begins deep\n- then not", ""},
		{"||Name||Size||\n|Pump|3 \\| 4|\n|[a|https://x.test/]|{color:red}red{color}|", "| Name | Size |\n| --- | --- |\n| Pump | 3 \\| 4 |\n| [a](<https://x.test/>) | red |", ""},
		{"|a|b|\n|c|", "|  |  |\n| --- | --- |\n| a | b |\n| c |  |", ""},
		{"Before\n{code:java|title=Main.java}\nint *a* = 1; // {{x}}\n{code}\nAfter", "Before\n\n```java\nint *a* = 1; // {{x}}\n```\n\nAfter", ""},
		{"{noformat}\n```\n*x*{noformat}", "````\n```\n*x*\n````", ""},
		{"{quote}First\n\n* a{quote} rest", "> First\n>\n> - a\n\nrest", ""},
		{"{panel:title=Mind|borderStyle=solid}Text{panel}", "> **Mind**\n>\n> Text", ""},
		{"bq. Said", "> Said", ""},
		{"a\n----\nb", "a\n\n---\n\nb", ""},
		{"[Site|https://x.test/a_b?c=1] [https://x.test] https://x.test/a_b_c. [mail|mailto:a@x.test]", "[Site](<https://x.test/a_b?c=1>) <https://x.test> <https://x.test/a_b_c>. [mail](<mailto:a@x.test>)", ""},
		{"[click|javascript:alert(1)] [x|file:///etc] [notes]", `\[click|javascript:alert(1)\] \[x|file:///etc\] \[notes\]`, ""},
		{"Ask [~ann] and [~gone], see [^plan.pdf] and !photo_1.png|thumbnail!. Wow! Really!", "Ask [@](user:1) and @gone, see plan.pdf and photo_1.png. Wow! Really!", ""},
		{"<script>alert(1)</script> & &lt;b&gt; [x](https://evil.test) `a`", "\\<script>alert(1)\\</script> & \\&lt;b\\&gt; \\[x\\](<https://evil.test>) \\`a\\`", ""},
		{"# \n#hashtag\n1. no list\n+ plus\n> no quote\n===", "\\#\\\n\\#hashtag\\\n1\\. no list\\\n\\+ plus\\\n\\> no quote\\\n\\===", ""},
		{"{gallery} and {chart:x=1} and {gallery}", "{gallery} and {chart:x=1} and {gallery}", "{gallery} {chart}"},
		{"{code}never closed *b*", "{code}\n\nnever closed **b**", "{code}"},
		{"a \\* b \\\\ c", "a \\* b \\\n c", ""},
		{"*не жирный", `\*не жирный`, ""},
		{"*жирный* текст", `**жирный** текст`, ""},
		{"", "", ""},
	} {
		w := &wiki{mention: func(name string) string {
			if name == "ann" {
				return "[@](user:1)"
			}
			return "@" + name
		}}
		if got := w.markdown(c.from); got != c.want || strings.Join(w.unknown, " ") != c.unknown {
			t.Errorf("%q:\n got %q %v\nwant %q", c.from, got, w.unknown, c.want)
		}
	}
}

// Nobody knows what stands in a Jira of twenty years. It must neither stop the import nor take long.
func FuzzWiki(f *testing.F) {
	for _, text := range []string{"{quote}{quote}{code}", "*_-+^~*_-+^~", "||a|[b|c]|\n|", "\\", "[~", "!x.png", "* a\n### b\n*-# c", "????", "{{}}"} {
		f.Add(text)
	}
	f.Fuzz(func(t *testing.T, text string) {
		w := &wiki{mention: func(name string) string { return "@" + name }}
		w.markdown(text)
	})
}

func TestWikiIsFast(t *testing.T) {
	for _, text := range []string{"*a ", "[a", "{code}", "{quote}", "{{a", "??a ", "_a*", "|a", "!a.png", "* a\n** b\n"} {
		w := &wiki{mention: func(name string) string { return name }}
		w.markdown(strings.Repeat(text, 30_000/len(text)))
	}
}
