package rabbitmq

import (
	"encoding/json"
	"fmt"
	"net/http"
	"net/url"
	"time"

	amqp "github.com/rabbitmq/amqp091-go"
)

type Client struct {
	Endpoint string
	Username string
	Password string
	Type     string
	TestMode bool
}

type QueueInfo struct {
	Messages int `json:"messages"`
}

func CreateClient(Endpoint string, Username string, Password string, Type string, TestMode bool) *Client {

	client := Client{
		Endpoint: Endpoint,
		Username: Username,
		Password: Password,
		Type:     Type,
		TestMode: TestMode,
	}

	return &client
}

func (client *Client) getQueue(Vhost string, QueueName string) (*QueueInfo, error) {
	if client.Type == "amqp" {
		return client.getQueueAmqp(Vhost, QueueName)
	} else {
		return client.getQueueHttpRabbitmq(Vhost, QueueName)
	}
}

func (client *Client) getQueueAmqp(Vhost string, QueueName string) (*QueueInfo, error) {
	dialEndpoint := &url.URL{
		Scheme: "amqp",
		Host:   client.Endpoint,
		Path:   "/" + Vhost,
	}

	_, err := amqp.ParseURI(dialEndpoint.String())
	if err != nil {
		return nil, err
	}

	dialEndpoint.User = url.UserPassword(client.Username, client.Password)

	conn, err := amqp.Dial(dialEndpoint.String())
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

	req, err := http.NewRequest("GET", apiEndpoint, nil)
	if err != nil {
		return nil, err
	}
	req.SetBasicAuth(client.Username, client.Password)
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
