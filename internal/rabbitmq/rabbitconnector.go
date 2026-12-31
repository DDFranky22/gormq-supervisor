package rabbitmq

import (
	"crypto/tls"
	"crypto/x509"
	"encoding/json"
	"fmt"
	"gormq-supervisor/internal/connection"
	"net/http"
	"net/url"
	"os"
	"strings"
	"time"

	amqp "github.com/rabbitmq/amqp091-go"
)

type Client struct {
	Protocol       string
	Endpoint       string
	Username       string
	Password       string
	CAFile         string
	ClientCertFile string
	ClientKeyFile  string
	TestMode       bool
}

type QueueInfo struct {
	Messages int `json:"messages"`
}

func CreateClient(config connection.ConnectionConfig, TestMode bool) *Client {

	client := Client{
		Protocol:       config.Protocol,
		Endpoint:       config.Endpoint,
		Username:       config.Username,
		Password:       config.Password,
		CAFile:         config.CAFile,
		ClientCertFile: config.ClientCertFile,
		ClientKeyFile:  config.ClientKeyFile,
		TestMode:       TestMode,
	}

	return &client
}

func (client *Client) getQueue(Vhost string, QueueName string) (*QueueInfo, error) {
	switch client.Protocol {
	case "amqp", "amqps":
		return client.getQueueAmqp(Vhost, QueueName)
	case "", "http", "https":
		return client.getQueueHttpRabbitmq(Vhost, QueueName)
	default:
		return nil, fmt.Errorf("unknown protocol %q", client.Protocol)
	}
}

func (client *Client) getQueueAmqp(Vhost string, QueueName string) (*QueueInfo, error) {

	dialEndpoint := &url.URL{
		Scheme: client.Protocol,
		Host:   client.Endpoint,
		Path:   "/" + Vhost,
	}

	_, err := amqp.ParseURI(dialEndpoint.String())
	if err != nil {
		return nil, err
	}

	dialEndpoint.User = url.UserPassword(client.Username, client.Password)

	var conn *amqp.Connection

	tlsConfig, err := client.getTLSConfiguration()
	if err != nil {
		return nil, err
	}

	conn, err = amqp.DialTLS(dialEndpoint.String(), tlsConfig)
	if err != nil {
		return nil, err
	}
	defer conn.Close()

	ch, err := conn.Channel()
	if err != nil {
		return nil, err
	}
	defer ch.Close()

	queueInfo, err := ch.QueueDeclarePassive(QueueName, false, false, false, false, nil)
	if err != nil {
		return nil, err
	}

	return &QueueInfo{Messages: queueInfo.Messages}, nil
}

func (client *Client) getQueueHttpRabbitmq(Vhost string, QueueName string) (*QueueInfo, error) {
	httpClient := &http.Client{
		Timeout: time.Second * 10,
	}

	apiEndpoint := client.Endpoint + "/api/queues/" + url.QueryEscape(Vhost) + "/" + url.QueryEscape(QueueName)

	if client.Protocol != "" {
		host := strings.TrimPrefix(client.Endpoint, "https://")
		host = strings.TrimPrefix(host, "http://")
		apiEndpoint = client.Protocol + "://" + host + "/api/queues/" + url.QueryEscape(Vhost) + "/" + url.QueryEscape(QueueName)
	}

	req, err := http.NewRequest("GET", apiEndpoint, nil)
	if err != nil {
		return nil, err
	}
	req.SetBasicAuth(client.Username, client.Password)

	tlsConfig, err := client.getTLSConfiguration()
	if err != nil {
		return nil, err
	}

	transport := http.DefaultTransport.(*http.Transport).Clone()
	transport.TLSClientConfig = tlsConfig
	transport.DisableKeepAlives = true
	httpClient.Transport = transport

	response, err := httpClient.Do(req)
	if err != nil {
		return nil, err
	}
	defer response.Body.Close()

	if response.StatusCode != http.StatusOK {
		return nil, fmt.Errorf("can't recover information for queue %v on virtual host %v", QueueName, Vhost)
	}

	var queueInfo QueueInfo
	json.NewDecoder(response.Body).Decode(&queueInfo)

	return &queueInfo, nil
}

func (client *Client) GetMessages(vhost string, queue string) (int, error) {
	if client.TestMode {
		return 1, nil
	}
	q, err := client.getQueue(vhost, queue)
	if err != nil {
		return 0, err
	}

	return q.Messages, nil
}

func (client *Client) getTLSConfiguration() (*tls.Config, error) {

	tlsConfig := &tls.Config{}

	if client.CAFile != "" {
		caCert, err := os.ReadFile(client.CAFile)
		if err != nil {
			return nil, err
		}
		caCertPool := x509.NewCertPool()
		certLoaded := caCertPool.AppendCertsFromPEM(caCert)
		if !certLoaded {
			return nil, fmt.Errorf("no valid certificate found in %v", client.CAFile)
		}
		tlsConfig.RootCAs = caCertPool
	}

	if client.ClientCertFile != "" || client.ClientKeyFile != "" {
		clientCert, err := tls.LoadX509KeyPair(client.ClientCertFile, client.ClientKeyFile)
		if err != nil {
			return nil, err
		}
		tlsConfig.Certificates = []tls.Certificate{clientCert}
	}
	return tlsConfig, nil
}
