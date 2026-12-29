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
var complaintImageTag = regexp.MustCompile(`(?i)<(?:img|source|image)\b[^>]*>?`)
var complaintImageSource = regexp.MustCompile(`(?i)(\b(?:src|srcset|href)\s*=\s*)("[^"]*"|'[^']*'|[^\s>]+)`)
var complaintEmbeddedImage = regexp.MustCompile(`(?i)(\burl\(\s*|!\[[^\]]*\]\(\s*)(?:"[^"]*"|'[^']*'|[^\s)>]+)`)

func withoutImageLinks(s string) string {
	s = complaintImageTag.ReplaceAllStringFunc(s, func(tag string) string {
		return complaintImageSource.ReplaceAllString(tag, "${1}[image omitted]")
	})
	s = complaintEmbeddedImage.ReplaceAllString(s, "${1}[image omitted]")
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
