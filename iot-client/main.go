package main

import (
	"crypto/tls"
	"crypto/x509"
	"encoding/json"
	"flag"
	"fmt"
	"log"
	"os"
	"os/signal"
	"syscall"
	"time"

	mqtt "github.com/eclipse/paho.mqtt.golang"
)

type Config struct {
	Endpoint          string `json:"endpoint"`
	Port              int    `json:"port"`
	ClientID          string `json:"client_id"`
	GeneratedClientID string `json:"clientId"`
	Topic             string `json:"topic"`
	TopicRules        string `json:"topicRules"`
	CertFile          string `json:"cert_file"`
	KeyFile           string `json:"key_file"`
	CAFile            string `json:"ca_file"`
}

func loadConfig(path string) (*Config, error) {
	data, err := os.ReadFile(path)
	if err != nil {
		return nil, fmt.Errorf("reading config: %w", err)
	}
	var cfg Config
	if err := json.Unmarshal(data, &cfg); err != nil {
		return nil, fmt.Errorf("parsing config: %w", err)
	}
	if cfg.Port == 0 {
		cfg.Port = 8883
	}
	if cfg.ClientID == "" {
		cfg.ClientID = cfg.GeneratedClientID
	}
	if cfg.Topic == "" {
		cfg.Topic = cfg.TopicRules
	}
	if cfg.CertFile == "" {
		cfg.CertFile = "certificate.pem"
	}
	if cfg.KeyFile == "" {
		cfg.KeyFile = "private.key"
	}
	if cfg.CAFile == "" {
		cfg.CAFile = "AmazonRootCA1.pem"
	}
	if cfg.Endpoint == "" || cfg.ClientID == "" || cfg.Topic == "" {
		return nil, fmt.Errorf("config requires endpoint, clientId/client_id, and topicRules/topic")
	}
	return &cfg, nil
}

func buildTLSConfig(certFile, keyFile, caFile string) (*tls.Config, error) {
	cert, err := tls.LoadX509KeyPair(certFile, keyFile)
	if err != nil {
		return nil, fmt.Errorf("loading cert/key pair: %w", err)
	}

	caCert, err := os.ReadFile(caFile)
	if err != nil {
		return nil, fmt.Errorf("reading CA cert: %w", err)
	}
	caPool := x509.NewCertPool()
	if !caPool.AppendCertsFromPEM(caCert) {
		return nil, fmt.Errorf("failed to parse CA cert")
	}

	return &tls.Config{
		Certificates: []tls.Certificate{cert},
		RootCAs:      caPool,
	}, nil
}

func main() {
	configPath := flag.String("config", "connection.json", "path to connection.json")
	flag.Parse()

	cfg, err := loadConfig(*configPath)
	if err != nil {
		log.Fatalf("Config error: %v", err)
	}

	tlsCfg, err := buildTLSConfig(cfg.CertFile, cfg.KeyFile, cfg.CAFile)
	if err != nil {
		log.Fatalf("TLS error: %v", err)
	}

	broker := fmt.Sprintf("tcps://%s:%d", cfg.Endpoint, cfg.Port)
	opts := mqtt.NewClientOptions().
		AddBroker(broker).
		SetClientID(cfg.ClientID).
		SetTLSConfig(tlsCfg).
		SetAutoReconnect(true).
		SetOnConnectHandler(func(c mqtt.Client) {
			log.Printf("Connected to %s", broker)
			token := c.Subscribe(cfg.Topic, 1, func(_ mqtt.Client, msg mqtt.Message) {
				log.Printf("[%s] %s", msg.Topic(), msg.Payload())
			})
			if !token.WaitTimeout(10 * time.Second) {
				log.Printf("Subscribe timed out: client_id=%s topic=%s", cfg.ClientID, cfg.Topic)
				return
			}
			if token.Error() != nil {
				log.Printf("Subscribe error: client_id=%s topic=%s: %v", cfg.ClientID, cfg.Topic, token.Error())
				return
			}
			log.Printf("Subscribed to topic: %s", cfg.Topic)
		}).
		SetConnectionLostHandler(func(_ mqtt.Client, err error) {
			log.Printf("Connection lost: %v", err)
		})

	client := mqtt.NewClient(opts)
	if token := client.Connect(); token.Wait() && token.Error() != nil {
		log.Fatalf("Connect error: %v", token.Error())
	}

	quit := make(chan os.Signal, 1)
	signal.Notify(quit, syscall.SIGINT, syscall.SIGTERM)
	<-quit

	log.Println("Disconnecting...")
	client.Disconnect(500)
}
