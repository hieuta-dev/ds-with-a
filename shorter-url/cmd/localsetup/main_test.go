package main

import (
	"strings"
	"testing"
)

func TestEverySettingIsRequired(t *testing.T) {
	for _, missing := range []string{"DYNAMODB_ENDPOINT", "AWS_REGION", "URLS_TABLE", "TICKETS_TABLE"} {
		err := run(func(name string) string {
			if name == missing {
				return ""
			}
			return "http://127.0.0.1:1"
		})
		if err == nil || !strings.Contains(err.Error(), missing+" is required") {
			t.Errorf("without %s: got %v", missing, err)
		}
	}
}
