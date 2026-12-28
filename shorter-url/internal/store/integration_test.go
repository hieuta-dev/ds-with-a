//go:build integration

package store_test

import (
	"testing"
	"time"

	"github.com/aws/aws-sdk-go-v2/service/dynamodb"
	"github.com/aws/aws-sdk-go-v2/service/dynamodb/types"

	"shorturl/internal/domain"
	"shorturl/internal/dynamo/local/localtest"
	"shorturl/internal/store"
)

// The item layout is specified in specs/database.md, and links outlive releases.
func TestItemLayout(t *testing.T) {
	cfg := localtest.Tables(t)
	client := localtest.Client(t, cfg)
	created := time.Date(2026, 1, 2, 5, 4, 5, 6, time.FixedZone("", 2*60*60))
	err := store.New(client, cfg.URLsTable).Create(t.Context(), domain.Link{
		ShortCode: "myLink1", LongURL: "https://example.com/#x", IsCustom: true, CreatedAt: created,
	})
	if err != nil {
		t.Fatal(err)
	}
	out, err := client.GetItem(t.Context(), &dynamodb.GetItemInput{
		TableName: &cfg.URLsTable,
		Key:       map[string]types.AttributeValue{"shortCode": &types.AttributeValueMemberS{Value: "myLink1"}},
	})
	if err != nil {
		t.Fatal(err)
	}
	if len(out.Item) != 4 {
		t.Errorf("got %d attributes, want 4: %v", len(out.Item), out.Item)
	}
	if v, ok := out.Item["longURL"].(*types.AttributeValueMemberS); !ok || v.Value != "https://example.com/#x" {
		t.Errorf("longURL = %#v", out.Item["longURL"])
	}
	if v, ok := out.Item["isCustom"].(*types.AttributeValueMemberBOOL); !ok || !v.Value {
		t.Errorf("isCustom = %#v", out.Item["isCustom"])
	}
	if v, ok := out.Item["createdAt"].(*types.AttributeValueMemberS); !ok || v.Value != "2026-01-02T03:04:05.000000006Z" {
		t.Errorf("createdAt = %#v", out.Item["createdAt"])
	}
}

func TestGetIgnoresUnknownAttributes(t *testing.T) {
	cfg := localtest.Tables(t)
	client := localtest.Client(t, cfg)
	_, err := client.PutItem(t.Context(), &dynamodb.PutItemInput{
		TableName: &cfg.URLsTable,
		Item: map[string]types.AttributeValue{
			"shortCode": &types.AttributeValueMemberS{Value: "abcdefg"},
			"longURL":   &types.AttributeValueMemberS{Value: "https://example.com/"},
			"isCustom":  &types.AttributeValueMemberBOOL{Value: false},
			"createdAt": &types.AttributeValueMemberS{Value: "2026-01-02T03:04:05Z"},
			"owner":     &types.AttributeValueMemberS{Value: "from the future"},
		},
	})
	if err != nil {
		t.Fatal(err)
	}
	l, err := store.New(client, cfg.URLsTable).Get(t.Context(), "abcdefg")
	if err != nil || l.LongURL != "https://example.com/" {
		t.Errorf("Get = %+v, %v", l, err)
	}
}
