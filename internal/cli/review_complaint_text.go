package cli

import (
	"regexp"
	"slices"
	"strings"

	"github.com/yuin/goldmark/ast"
	"github.com/yuin/goldmark/parser"
	"github.com/yuin/goldmark/text"
	"github.com/yuin/goldmark/util"
)

// The queue, proposal and sealed edition use different media fields. Keep
// flags such as coverSensitive and the reason code "cover".
var complaintKey = strings.NewReplacer("_", "", "-", "")
var complaintMediaField = regexp.MustCompile(`(?i)^(?:role|card|author|user|reporter|profile|review|alternate|sensitive|preview|original|share|background|cover)*(?:artwork|avatar|background|cover|image|img|picture|photo|thumbnail|poster|icon|banner|portrait|illustration)(?:landscape|portrait|review|small|large)?s?(?:urls?|src|uri|path)?$`)

// Notes, greetings and opening pages can also contain inline images. Remove
// the link, leaving surrounding text and ordinary reference links intact.
var complaintImageLink = regexp.MustCompile(`(?i)(data:image/[^\s"'<>)]*|(?:https?:)?//[^\s"'<>)]*?\.(?:png|jpe?g|gif|webp|avif|svgz?|bmp|ico|tiff?|heic|apng|jxl)(?:[?#][^\s"'<>)]*)?\b)`)
var complaintImageTag = regexp.MustCompile(`(?i)<(?:img|source|image|video)\b(?:"[^"]*"|'[^']*'|[^"'>])*>`)
var complaintAttribute = regexp.MustCompile(`(?i)([\w:-]+)(\s*=\s*)("[^"]*"|'[^']*'|[^\s>]+)`)
var complaintCSSImage = regexp.MustCompile(`(?i)(?:\b(?:background|border-image|list-style|mask|cursor|content)(?:-image|-source)?\s*:[^;{}<>]*|^\s*url\([^)]*\))`)
var complaintCSSURL = regexp.MustCompile(`(?i)(\burl\(\s*)(?:"[^"]*"|'[^']*'|[^\s)]+)`)

// Keep the rest of each tag verbatim, including quoted '>' characters.
// A source element's src can point to audio or video. Pictures use srcset.
func maskComplaintTag(tag string) string {
	kind := strings.ToLower(strings.Fields(tag)[0])
	return complaintAttribute.ReplaceAllStringFunc(tag, func(attr string) string {
		parts := complaintAttribute.FindStringSubmatch(attr)
		name := strings.ToLower(parts[1])
		image := name == "poster" || name == "srcset" || name == "data-srcset" ||
			(kind == "<img" && (name == "src" || name == "data-src")) ||
			(kind == "<image" && (name == "href" || name == "xlink:href"))
		if image {
			return parts[1] + parts[2] + "[image omitted]"
		}
		return attr
	})
}

// Like the card renderer, treat HTML tags as literal Markdown text.
var complaintMarkdown = parser.NewParser(
	parser.WithBlockParsers(slices.DeleteFunc(parser.DefaultBlockParsers(), func(p util.PrioritizedValue) bool {
		return p.Value == parser.NewHTMLBlockParser()
	})...),
	parser.WithInlineParsers(slices.DeleteFunc(parser.DefaultInlineParsers(), func(p util.PrioritizedValue) bool {
		return p.Value == parser.NewRawHTMLParser()
	})...),
	parser.WithParagraphTransformers(parser.DefaultParagraphTransformers()...),
)

// Goldmark resolves inline and reference images (including definitions inside
// lists). Its destinations are slices of the source. Only mask those spans:
// replacing URL strings globally would also alter unrelated links and prose.
func maskMarkdownImages(s string) string {
	if !strings.Contains(s, "![") {
		return s
	}
	src := []byte(s + "\n")
	doc := complaintMarkdown.Parse(text.NewReader(src))
	targets := make(map[*byte]int)
	ast.Walk(doc, func(n ast.Node, entering bool) (ast.WalkStatus, error) {
		if image, ok := n.(*ast.Image); ok && entering && len(image.Destination) > 0 {
			targets[&image.Destination[0]] = len(image.Destination)
		}
		return ast.WalkContinue, nil
	})
	if len(targets) == 0 {
		return s
	}
	var out strings.Builder
	start := 0
	for i := 0; i < len(s); i++ {
		if size := targets[&src[i]]; size != 0 {
			out.WriteString(s[start:i])
			out.WriteString("[image omitted]")
			start = i + size
			i = start - 1
		}
	}
	out.WriteString(s[start:])
	return out.String()
}

func withoutImageLinks(s string) string {
	s = maskMarkdownImages(s)
	s = complaintImageTag.ReplaceAllStringFunc(s, maskComplaintTag)
	s = complaintCSSImage.ReplaceAllStringFunc(s, func(css string) string {
		return complaintCSSURL.ReplaceAllString(css, "${1}[image omitted]")
	})
	return complaintImageLink.ReplaceAllString(s, "[image omitted]")
}

func complaintText(v any) any {
	switch x := v.(type) {
	case map[string]any:
		for key, value := range x {
			if complaintMediaField.MatchString(complaintKey.Replace(key)) {
				delete(x, key)
			} else {
				x[key] = complaintText(value)
			}
		}
	case []any:
		for i, item := range x {
			x[i] = complaintText(item)
		}
	case string:
		return withoutImageLinks(x)
	}
	return v
}
