package main

import (
	"context"
	"fmt"
	"log"
	"os"

	"github.com/aws/aws-lambda-go/lambda"
	"github.com/aws/aws-sdk-go/aws"
	"github.com/aws/aws-sdk-go/aws/session"
	"github.com/aws/aws-sdk-go/service/dynamodb"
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

	sess, err := session.NewSession()
	if err != nil {
		log.Printf("Failed to create session: %v", err)
		return "", err
	}

	svc := dynamodb.New(sess)
	// Poll the table
	input := &dynamodb.ScanInput{
		TableName: aws.String(tableName),
	}

	result, err := svc.Scan(input)
	if err != nil {
		log.Printf("Failed to scan table: %v", err)
		return "", err
	}

	log.Printf("Polled %d distinct client IPs from %s", len(result.Items), tableName)
	for _, item := range result.Items {
		clientID := "unknown"
		if clientIDAttr, ok := item["clientID"]; ok && clientIDAttr.S != nil {
			clientID = *clientIDAttr.S
		}
		ip := "unknown"
		if ipAttr, ok := item["ip"]; ok && ipAttr.S != nil {
			ip = *ipAttr.S
		}
		log.Printf("Client: %s, IP: %s", clientID, ip)
	}

	return fmt.Sprintf("Polled successfully: %d items", len(result.Items)), nil
}

func main() {
	lambda.Start(handler)
}
