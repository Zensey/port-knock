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
	tableName := os.Getenv("SERVER_IP_TABLE_NAME")
	if tableName == "" {
		tableName = "server_ips"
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

	// log.Printf("Polled %d distinct server IP records from %s", len(result.Items), tableName)
	for _, item := range result.Items {
		subject := "unknown"
		if attr, ok := item["subject"]; ok {
			if s, ok := attr.(*types.AttributeValueMemberS); ok {
				subject = s.Value
			}
		}
		serverIPs := []string{}
		if attr, ok := item["serverIPs"]; ok {
			if ss, ok := attr.(*types.AttributeValueMemberSS); ok {
				serverIPs = append(serverIPs, ss.Value...)
			}
		} else if attr, ok := item["serverIP"]; ok {
			if s, ok := attr.(*types.AttributeValueMemberS); ok {
				serverIPs = append(serverIPs, s.Value)
			}
		}
		if len(serverIPs) == 0 {
			serverIPs = append(serverIPs, "unknown")
		}
		_, _ = subject, serverIPs
		// log.Printf("Subject: %s, Server IPs: %v", subject, serverIPs)
	}

	return fmt.Sprintf("Polled successfully: %d items", len(result.Items)), nil
}

func main() {
	lambda.Start(handler)
}
