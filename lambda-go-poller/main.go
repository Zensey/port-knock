package main

import (
	"context"
	"fmt"
	"log"
	"os"

	"github.com/aws/aws-lambda-go/lambda"
	"github.com/aws/aws-sdk-go-v2/config"
	"github.com/aws/aws-sdk-go-v2/service/dynamodb"
	"github.com/aws/aws-sdk-go-v2/service/dynamodb/types"
)

type Event struct {
	// A CloudWatch event schedule doesn't require a strict payload format,
	// but we can define an empty struct if we don't care about its fields.
}

func handler(ctx context.Context, event Event) (string, error) {
	tableName := os.Getenv("CLIENT_IP_TABLE_NAME")
	if tableName == "" {
		tableName = "client_ips"
	}

	cfg, err := config.LoadDefaultConfig(ctx)
	if err != nil {
		log.Printf("Failed to load config: %v", err)
		return "", err
	}

	svc := dynamodb.NewFromConfig(cfg)
	// Poll the table
	input := &dynamodb.ScanInput{
		TableName: &tableName,
	}

	result, err := svc.Scan(ctx, input)
	if err != nil {
		log.Printf("Failed to scan table: %v", err)
		return "", err
	}

	// log.Printf("Polled %d distinct client IPs from %s", len(result.Items), tableName)
	for _, item := range result.Items {
		clientID := "unknown"
		if attr, ok := item["clientID"]; ok {
			if s, ok := attr.(*types.AttributeValueMemberS); ok {
				clientID = s.Value
			}
		}
		ip := "unknown"
		if attr, ok := item["ip"]; ok {
			if s, ok := attr.(*types.AttributeValueMemberS); ok {
				ip = s.Value
			}
		}
		_, _ = clientID, ip
		// log.Printf("Client: %s, IP: %s", clientID, ip)
	}

	return fmt.Sprintf("Polled successfully: %d items", len(result.Items)), nil
}

func main() {
	lambda.Start(handler)
}
