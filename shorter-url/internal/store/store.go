// Package store keeps links in the DynamoDB urls table.
package store

import (
	"context"
	"errors"
	"fmt"
	"time"

	"github.com/aws/aws-sdk-go-v2/aws"
	"github.com/aws/aws-sdk-go-v2/service/dynamodb"
	"github.com/aws/aws-sdk-go-v2/service/dynamodb/types"

	"shorturl/internal/domain"
)

// Attributes of the urls table; see specs/database.md.
const (
	attrShortCode = "shortCode"
	attrLongURL   = "longURL"
	attrIsCustom  = "isCustom"
	attrCreatedAt = "createdAt"
)

// API is the part of the DynamoDB client the store uses. The instance role
// allows only these actions on the table (specs/contracts/config.md).
type API interface {
	GetItem(context.Context, *dynamodb.GetItemInput, ...func(*dynamodb.Options)) (*dynamodb.GetItemOutput, error)
	PutItem(context.Context, *dynamodb.PutItemInput, ...func(*dynamodb.Options)) (*dynamodb.PutItemOutput, error)
}

// Store implements domain.LinkStore.
type Store struct {
	api   API
	table string
}

var _ domain.LinkStore = (*Store)(nil)

func New(api API, table string) *Store {
	return &Store{api: api, table: table}
}

func (s *Store) Create(ctx context.Context, l domain.Link) error {
	_, err := s.api.PutItem(ctx, &dynamodb.PutItemInput{
		TableName: &s.table,
		Item: map[string]types.AttributeValue{
			attrShortCode: &types.AttributeValueMemberS{Value: l.ShortCode},
			attrLongURL:   &types.AttributeValueMemberS{Value: l.LongURL},
			attrIsCustom:  &types.AttributeValueMemberBOOL{Value: l.IsCustom},
			attrCreatedAt: &types.AttributeValueMemberS{Value: l.CreatedAt.UTC().Format(time.RFC3339Nano)},
		},
		ConditionExpression: aws.String("attribute_not_exists(" + attrShortCode + ")"),
	})
	var failed *types.ConditionalCheckFailedException
	if errors.As(err, &failed) {
		return domain.ErrCodeTaken
	}
	if err != nil {
		return fmt.Errorf("store: create %q: %w", l.ShortCode, err)
	}
	return nil
}

func (s *Store) Get(ctx context.Context, code string) (domain.Link, error) {
	out, err := s.api.GetItem(ctx, &dynamodb.GetItemInput{
		TableName:      &s.table,
		Key:            map[string]types.AttributeValue{attrShortCode: &types.AttributeValueMemberS{Value: code}},
		ConsistentRead: aws.Bool(true),
	})
	if err != nil {
		return domain.Link{}, fmt.Errorf("store: get %q: %w", code, err)
	}
	if len(out.Item) == 0 {
		return domain.Link{}, domain.ErrNotFound
	}
	l, err := decode(out.Item)
	if err != nil {
		return domain.Link{}, fmt.Errorf("store: decode %q: %w", code, err)
	}
	return l, nil
}

// decode reads the attributes it knows and ignores any others, so that new ones
// can be added while older servers are still running.
func decode(item map[string]types.AttributeValue) (domain.Link, error) {
	code, ok1 := item[attrShortCode].(*types.AttributeValueMemberS)
	longURL, ok2 := item[attrLongURL].(*types.AttributeValueMemberS)
	custom, ok3 := item[attrIsCustom].(*types.AttributeValueMemberBOOL)
	created, ok4 := item[attrCreatedAt].(*types.AttributeValueMemberS)
	if !ok1 || !ok2 || !ok3 || !ok4 {
		return domain.Link{}, errors.New("attribute missing or of the wrong type")
	}
	at, err := time.Parse(time.RFC3339Nano, created.Value)
	if err != nil {
		return domain.Link{}, err
	}
	return domain.Link{
		ShortCode: code.Value,
		LongURL:   longURL.Value,
		IsCustom:  custom.Value,
		CreatedAt: at.UTC(),
	}, nil
}
