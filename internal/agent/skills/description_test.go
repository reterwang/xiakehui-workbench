package skills

import (
	"fmt"
	"testing"
)

func TestParseSkillDescriptionStructuredText(t *testing.T) {
	for _, description := range []string{
		"Explain a topic. Use /eli5 <topic>.",
		`Fetch XML: <request><id>123</id></request>`,
		`Fetch JSON: {"query":"<topic>","limit":10}`,
	} {
		t.Run(description, func(t *testing.T) {
			content := fmt.Sprintf("---\nname: fetch-data\ndescription: |-\n  %s\n---\nReturn JSON or XML.\n", description)
			skill, err := ParseSkillFile(content)
			if err != nil {
				t.Fatal(err)
			}
			if skill.Description != description || skill.Instructions != "Return JSON or XML." || skill.FrontmatterRepaired {
				t.Fatalf("description or instructions changed: %+v", skill)
			}
			metadata, err := ParseSkillMetadata(content)
			if err != nil || metadata.Description != skill.Description {
				t.Fatalf("metadata differs: %+v, %v", metadata, err)
			}
		})
	}
}
