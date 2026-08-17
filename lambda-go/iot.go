package main

import (
	"archive/zip"
	"bytes"
	"context"
	"encoding/base64"
	"encoding/json"
	"fmt"
	"log"
	"net/http"
	"os"
	"strings"
	"time"

	"github.com/aws/aws-lambda-go/events"
	"github.com/aws/aws-sdk-go-v2/config"
	"github.com/aws/aws-sdk-go-v2/service/dynamodb"
	"github.com/aws/aws-sdk-go-v2/service/dynamodb/types"
	"github.com/aws/aws-sdk-go-v2/service/iot"
	"github.com/aws/aws-sdk-go-v2/service/iotdataplane"
)

type iotCertRecord struct {
	CertificateArn string
	CertificatePem string
	PrivateKey     string
	ThingName      string
	Endpoint       string
	CreatedAt      string
}

func iotThingName(subject, serverIP string) string {
	// IoT Thing names must match [a-zA-Z0-9:_-]+
	// Cognito subjects are UUIDs, so they are safe as-is; server IPs use dots
	// (and possibly colons for IPv6), so dots are swapped for dashes.
	safeIP := strings.ReplaceAll(serverIP, ".", "-")
	return subject + "_" + safeIP
}

// iotCertKey builds the DynamoDB primary key for a subject+serverIP pair.
func iotCertKey(subject, serverIP string) string {
	return subject + "#" + serverIP
}

// serverIPOwnedBySubject checks whether serverIP is one of the subject's saved servers.
func serverIPOwnedBySubject(ctx context.Context, subject, serverIP string) (bool, error) {
	serverIpTable := os.Getenv("SERVER_IP_TABLE_NAME")
	ownedIPs, err := getServerIPs(ctx, serverIpTable, subject)
	if err != nil {
		return false, err
	}
	for _, ip := range ownedIPs {
		if ip == serverIP {
			return true, nil
		}
	}
	return false, nil
}

// provisionIotClient creates (or returns existing) IoT Thing + certificate for a
// specific server belonging to a subject. Each server gets its own Thing,
// certificate/key pair, and DynamoDB record so it can be re-downloaded.
func provisionIotClient(ctx context.Context, subject, serverIP string) (*iotCertRecord, error) {
	certTableName := os.Getenv("IOT_CERT_TABLE_NAME")
	thingTypeName := os.Getenv("IOT_THING_TYPE")
	policyName := os.Getenv("IOT_POLICY_NAME")

	cfg, err := config.LoadDefaultConfig(ctx)
	if err != nil {
		return nil, fmt.Errorf("load config: %w", err)
	}

	iotSvc := iot.NewFromConfig(cfg)
	ddbSvc := dynamodb.NewFromConfig(cfg)

	// Resolve IoT endpoint (ATS endpoint for MQTT).
	endpointOut, err := iotSvc.DescribeEndpoint(ctx, &iot.DescribeEndpointInput{
		EndpointType: awsString("iot:Data-ATS"),
	})
	if err != nil {
		return nil, fmt.Errorf("describe endpoint: %w", err)
	}
	endpoint := *endpointOut.EndpointAddress

	thingName := iotThingName(subject, serverIP)
	certKey := iotCertKey(subject, serverIP)

	// Check DynamoDB for an existing cert record.
	if certTableName != "" {
		getOut, err := ddbSvc.GetItem(ctx, &dynamodb.GetItemInput{
			TableName: &certTableName,
			Key: map[string]types.AttributeValue{
				"id": &types.AttributeValueMemberS{Value: certKey},
			},
			ConsistentRead: awsBool(true),
		})
		if err == nil && getOut.Item != nil {
			rec := iotCertRecord{Endpoint: endpoint}
			if v, ok := getOut.Item["certificateArn"]; ok {
				rec.CertificateArn = v.(*types.AttributeValueMemberS).Value
			}
			if v, ok := getOut.Item["certificatePem"]; ok {
				rec.CertificatePem = v.(*types.AttributeValueMemberS).Value
			}
			if v, ok := getOut.Item["privateKey"]; ok {
				rec.PrivateKey = v.(*types.AttributeValueMemberS).Value
			}
			if v, ok := getOut.Item["thingName"]; ok {
				rec.ThingName = v.(*types.AttributeValueMemberS).Value
			}
			if v, ok := getOut.Item["createdAt"]; ok {
				rec.CreatedAt = v.(*types.AttributeValueMemberS).Value
			}
			if rec.CertificatePem != "" && rec.PrivateKey != "" {
				return &rec, nil
			}
		}
	}

	// Create or confirm the IoT Thing exists.
	_, err = iotSvc.CreateThing(ctx, &iot.CreateThingInput{
		ThingName:     &thingName,
		ThingTypeName: &thingTypeName,
	})
	if err != nil {
		// If the thing already exists, that is fine; any other error is fatal.
		if !isAlreadyExistsError(err) {
			return nil, fmt.Errorf("create thing: %w", err)
		}
	}

	// Create a new certificate with keys.
	certOut, err := iotSvc.CreateKeysAndCertificate(ctx, &iot.CreateKeysAndCertificateInput{
		SetAsActive: true,
	})
	if err != nil {
		return nil, fmt.Errorf("create certificate: %w", err)
	}

	// Attach the IoT policy to the certificate.
	_, err = iotSvc.AttachPolicy(ctx, &iot.AttachPolicyInput{
		PolicyName: &policyName,
		Target:     certOut.CertificateArn,
	})
	if err != nil {
		return nil, fmt.Errorf("attach policy: %w", err)
	}

	// Attach the certificate to the thing.
	_, err = iotSvc.AttachThingPrincipal(ctx, &iot.AttachThingPrincipalInput{
		ThingName: &thingName,
		Principal: certOut.CertificateArn,
	})
	if err != nil {
		return nil, fmt.Errorf("attach thing principal: %w", err)
	}

	createdAt := time.Now().UTC().Format(time.RFC3339)

	rec := &iotCertRecord{
		CertificateArn: *certOut.CertificateArn,
		CertificatePem: *certOut.CertificatePem,
		PrivateKey:     *certOut.KeyPair.PrivateKey,
		ThingName:      thingName,
		Endpoint:       endpoint,
		CreatedAt:      createdAt,
	}

	// Persist cert metadata to DynamoDB.
	if certTableName != "" {
		_, err = ddbSvc.PutItem(ctx, &dynamodb.PutItemInput{
			TableName: &certTableName,
			Item: map[string]types.AttributeValue{
				"id":             &types.AttributeValueMemberS{Value: certKey},
				"subject":        &types.AttributeValueMemberS{Value: subject},
				"serverIP":       &types.AttributeValueMemberS{Value: serverIP},
				"certificateArn": &types.AttributeValueMemberS{Value: rec.CertificateArn},
				"certificatePem": &types.AttributeValueMemberS{Value: rec.CertificatePem},
				"privateKey":     &types.AttributeValueMemberS{Value: rec.PrivateKey},
				"thingName":      &types.AttributeValueMemberS{Value: rec.ThingName},
				"createdAt":      &types.AttributeValueMemberS{Value: rec.CreatedAt},
			},
		})
		if err != nil {
			log.Printf("Warning: failed to persist IoT cert record to DynamoDB: %v", err)
		}
	}

	return rec, nil
}

// buildCertBundle creates a ZIP archive containing the certificate, private key, and a connection config.
func buildCertBundle(rec *iotCertRecord) ([]byte, error) {
	var buf bytes.Buffer
	w := zip.NewWriter(&buf)

	files := map[string]string{
		"certificate.pem": rec.CertificatePem,
		"private.key":     rec.PrivateKey,
	}

	connConfig := map[string]string{
		"endpoint":   rec.Endpoint,
		"thingName":  rec.ThingName,
		"clientId":   rec.ThingName,
		"topicRules": fmt.Sprintf("clients/%s/rules", rec.ThingName),
		"topicStatus": fmt.Sprintf("clients/%s/status", rec.ThingName),
	}
	configJSON, err := json.MarshalIndent(connConfig, "", "  ")
	if err != nil {
		return nil, err
	}
	files["connection.json"] = string(configJSON)

	for name, content := range files {
		f, err := w.Create(name)
		if err != nil {
			return nil, err
		}
		if _, err := f.Write([]byte(content)); err != nil {
			return nil, err
		}
	}

	if err := w.Close(); err != nil {
		return nil, err
	}
	return buf.Bytes(), nil
}

// handleIotProvision provisions an IoT Thing + certificate for a specific server
// belonging to the authenticated user, and returns a ZIP bundle with the credentials.
func handleIotProvision(ctx context.Context, req events.APIGatewayV2HTTPRequest) (events.APIGatewayV2HTTPResponse, error) {
	idToken := getCookie(req, "id_token")
	if idToken == "" {
		return events.APIGatewayV2HTTPResponse{
			StatusCode: http.StatusFound,
			Headers:    map[string]string{"Location": "/login"},
		}, nil
	}

	parsedToken, err := validateToken(ctx, idToken)
	if err != nil {
		return events.APIGatewayV2HTTPResponse{
			StatusCode: http.StatusFound,
			Headers:    map[string]string{"Location": "/login"},
			Cookies:    []string{"id_token=; Path=/; Expires=Thu, 01 Jan 1970 00:00:00 GMT"},
		}, nil
	}

	subject := parsedToken.Subject()

	serverIP := strings.TrimSpace(req.QueryStringParameters["server_ip"])
	if serverIP == "" {
		return events.APIGatewayV2HTTPResponse{StatusCode: 400, Body: "server_ip query parameter is required"}, nil
	}

	owned, err := serverIPOwnedBySubject(ctx, subject, serverIP)
	if err != nil {
		log.Printf("Failed to load server IPs for subject %s: %v", subject, err)
		return events.APIGatewayV2HTTPResponse{StatusCode: 500, Body: "Failed to verify server ownership"}, nil
	}
	if !owned {
		return events.APIGatewayV2HTTPResponse{StatusCode: 404, Body: "Unknown server IP"}, nil
	}

	rec, err := provisionIotClient(ctx, subject, serverIP)
	if err != nil {
		log.Printf("IoT provisioning failed for subject %s server %s: %v", subject, serverIP, err)
		return events.APIGatewayV2HTTPResponse{
			StatusCode: 500,
			Body:       "IoT provisioning failed. Please try again later.",
		}, nil
	}

	zipData, err := buildCertBundle(rec)
	if err != nil {
		log.Printf("Failed to build cert bundle: %v", err)
		return events.APIGatewayV2HTTPResponse{StatusCode: 500, Body: "Failed to build certificate bundle"}, nil
	}

	return events.APIGatewayV2HTTPResponse{
		StatusCode: http.StatusOK,
		Headers: map[string]string{
			"Content-Type":        "application/zip",
			"Content-Disposition": fmt.Sprintf("attachment; filename=\"iot-client-%s.zip\"", rec.ThingName),
		},
		Body:            base64.StdEncoding.EncodeToString(zipData),
		IsBase64Encoded: true,
	}, nil
}

// publishTestMessage publishes a retained "test" message to a thing's rules topic,
// so a reconnecting device picks it up even if it was offline when this was sent.
func publishTestMessage(ctx context.Context, thingName string) error {
	cfg, err := config.LoadDefaultConfig(ctx)
	if err != nil {
		return fmt.Errorf("load config: %w", err)
	}

	iotSvc := iot.NewFromConfig(cfg)
	endpointOut, err := iotSvc.DescribeEndpoint(ctx, &iot.DescribeEndpointInput{
		EndpointType: awsString("iot:Data-ATS"),
	})
	if err != nil {
		return fmt.Errorf("describe endpoint: %w", err)
	}
	dataEndpoint := "https://" + *endpointOut.EndpointAddress

	dataSvc := iotdataplane.NewFromConfig(cfg, func(o *iotdataplane.Options) {
		o.BaseEndpoint = &dataEndpoint
	})

	topic := fmt.Sprintf("clients/%s/rules", thingName)
	_, err = dataSvc.Publish(ctx, &iotdataplane.PublishInput{
		Topic:   &topic,
		Payload: []byte("test"),
		Qos:     1,
		Retain:  true,
	})
	if err != nil {
		return fmt.Errorf("publish: %w", err)
	}
	return nil
}

// handleIotPing sends a "test" message to a specific server's rules topic so the
// operator can confirm the device is receiving updates.
func handleIotPing(ctx context.Context, req events.APIGatewayV2HTTPRequest) (events.APIGatewayV2HTTPResponse, error) {
	idToken := getCookie(req, "id_token")
	if idToken == "" {
		return events.APIGatewayV2HTTPResponse{
			StatusCode: http.StatusFound,
			Headers:    map[string]string{"Location": "/login"},
		}, nil
	}

	parsedToken, err := validateToken(ctx, idToken)
	if err != nil {
		return events.APIGatewayV2HTTPResponse{
			StatusCode: http.StatusFound,
			Headers:    map[string]string{"Location": "/login"},
			Cookies:    []string{"id_token=; Path=/; Expires=Thu, 01 Jan 1970 00:00:00 GMT"},
		}, nil
	}

	subject := parsedToken.Subject()

	serverIP := strings.TrimSpace(req.QueryStringParameters["server_ip"])
	if serverIP == "" {
		return events.APIGatewayV2HTTPResponse{StatusCode: 400, Body: "server_ip query parameter is required"}, nil
	}

	owned, err := serverIPOwnedBySubject(ctx, subject, serverIP)
	if err != nil {
		log.Printf("Failed to load server IPs for subject %s: %v", subject, err)
		return events.APIGatewayV2HTTPResponse{StatusCode: 500, Body: "Failed to verify server ownership"}, nil
	}
	if !owned {
		return events.APIGatewayV2HTTPResponse{StatusCode: 404, Body: "Unknown server IP"}, nil
	}

	thingName := iotThingName(subject, serverIP)
	if err := publishTestMessage(ctx, thingName); err != nil {
		log.Printf("Ping failed for thing %s: %v", thingName, err)
		return events.APIGatewayV2HTTPResponse{StatusCode: 500, Body: "Failed to send ping"}, nil
	}

	return events.APIGatewayV2HTTPResponse{
		StatusCode: http.StatusFound,
		Headers:    map[string]string{"Location": "/"},
	}, nil
}

// isAlreadyExistsError checks if the IoT error is a ResourceAlreadyExistsException.
func isAlreadyExistsError(err error) bool {
	if err == nil {
		return false
	}
	msg := err.Error()
	return strings.Contains(msg, "ResourceAlreadyExistsException") ||
		strings.Contains(msg, "already exists")
}
