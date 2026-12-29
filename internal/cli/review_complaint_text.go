package cli

import (
	"regexp"
	"strings"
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
var complaintMarkdownImage = regexp.MustCompile(`(!\[[^\]]*\]\(\s*)(?:<[^>]*>|[^\s)]+)`)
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

func withoutImageLinks(s string) string {
	s = complaintImageTag.ReplaceAllStringFunc(s, maskComplaintTag)
	s = complaintCSSImage.ReplaceAllStringFunc(s, func(css string) string {
		return complaintCSSURL.ReplaceAllString(css, "${1}[image omitted]")
	})
	s = complaintMarkdownImage.ReplaceAllString(s, "${1}[image omitted]")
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
