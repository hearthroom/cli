package preset

import (
	"fmt"
	"maps"
	"slices"
	"strings"
)

var responseConditionOptions = map[string][]string{
	"agencies":     {"coauthor", "protect"},
	"perspectives": {"card", "first_user", "second_user", "third_limited", "third_omniscient"},
	"lengths":      {"auto", "recommended", "target"},
	"paces":        {"natural", "linger", "advance"},
	"styles":       {"default", "guided", "card", "custom"},
}

func hasResponseCondition(condition object) bool {
	for key := range condition {
		if responseConditionOptions[key] != nil || key == "min_length_target" || key == "max_length_target" {
			return true
		}
	}
	return false
}

func checkEntryCondition(index int, id string, value any, report *Report) error {
	path := fmt.Sprintf("prompts[%d].suki_when", index)
	condition, ok := value.(object)
	if !ok {
		return fmt.Errorf("%s must be an object", path)
	}
	bounds := map[string]int64{}
	hasCondition := false
	for _, key := range slices.Sorted(maps.Keys(condition)) {
		value := condition[key]
		switch key {
		case "min_turn", "max_turn", "min_history_chars", "max_history_chars":
			floor := int64(0)
			if key == "min_turn" || key == "max_turn" {
				floor = 1
			}
			n, ok := integer(value)
			if !ok || n < floor {
				return fmt.Errorf("%s.%s must be an integer greater than or equal to %d", path, key, floor)
			}
			bounds[key] = n
			hasCondition = true
		case "min_length_target", "max_length_target":
			n, ok := integer(value)
			if !ok {
				return fmt.Errorf("%s.%s must be an integer", path, key)
			}
			bounds[key] = n
			hasCondition = true
		case "model_families":
			items, ok := value.([]any)
			if !ok {
				return fmt.Errorf("%s.model_families must be an array of lowercase strings", path)
			}
			for _, item := range items {
				family, ok := item.(string)
				if !ok || family == "" || family != strings.TrimSpace(family) || family != strings.ToLower(family) {
					return fmt.Errorf("%s.model_families requires nonempty lowercase strings without surrounding whitespace", path)
				}
			}
			hasCondition = true
		default:
			options := responseConditionOptions[key]
			if options == nil {
				report.Warnings = append(report.Warnings, fmt.Sprintf("%s.%s is unknown and will be ignored", path, key))
				continue
			}
			items, ok := value.([]any)
			if !ok {
				return fmt.Errorf("%s.%s must be an array", path, key)
			}
			for _, item := range items {
				option, _ := item.(string)
				if !slices.Contains(options, option) {
					return fmt.Errorf("%s.%s accepts %s", path, key, strings.Join(options, ", "))
				}
			}
			hasCondition = true
		}
	}
	for _, pair := range [][2]string{{"min_turn", "max_turn"}, {"min_history_chars", "max_history_chars"}, {"min_length_target", "max_length_target"}} {
		minimum, hasMin := bounds[pair[0]]
		maximum, hasMax := bounds[pair[1]]
		if hasMin && hasMax && minimum > maximum {
			return fmt.Errorf("%s.%s must be less than or equal to %s", path, pair[0], pair[1])
		}
	}
	if hasCondition && slices.Contains(frameworkEntries, id) {
		report.Warnings = append(report.Warnings, fmt.Sprintf("%s is ignored on a platform-owned marker", path))
	}
	return nil
}
