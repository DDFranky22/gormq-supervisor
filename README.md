# gormq-supervisor
A program in go that launches commands (jobs) based on configuration only if there are messages in `RabbitMQ`

## Why does this exist?
I found myself in a situation where I had multiple queues on RabbitMQ (20+) and the impossibility to have a program that constantly listen on the queue for incoming messages.
The first approach was to use crontab to execute a bash file with the processes that needs to be executed every 1 minute.
The second solution was to use a program like supervisor to constantly launch processes that interrogate RabbitMQ and then execute if there were any messages in the queue. 
However with the increase of the number of queues, for both solutions, it also meant an increased CPU load, and the processes will start even if there were no messages in queue.
supervisor also has the drawback that if there are no messages in queue and the process exists (due to natural timeout), it will not wait up to a minute like with crontab but it will spin the process back up immediately. This is by design (and correct) for supervisor, and is kind of a pain in my situation.

Therefore I needed to create a program that:
- retrieved the number of messages in a specific queue
- if there is a message (or the designated number of messages) will start the process

All of this could have been avoided writing a program that will constantly listen to incoming messages for a specific exchange, but I was out of luck. Maybe this is also your case.
Hope this helps.

## Dependencies
This program depends on:
- RabbitMQ > 3.6.0
- RabbitMQ management plugin (only for connections with protocol `http` or `https`, or without a protocol)
- port `9000` (can be configured)

It retrieves the number of messages in a specific queue either with the management plugin HTTP API or by connecting directly to RabbitMQ via AMQP, depending on the `protocol` of the connection

## Terminology
There are two main resources in this program:
- Connections
- Jobs
### Connections
Simply put, the connection to the RabbitMQ instance. They are composed as such:
- Name: custom name of the connection. This should be unique since it will be used to indicate the connection to a single job
- Protocol: how to connect to RabbitMQ. Values not listed here give an error
  - `http` or `https`: management plugin HTTP API
  - `amqp` or `amqps`: direct connection
  - missing: management plugin HTTP API, with `http://` or `https://` written in the endpoint
- Endpoint: where to find RabbitMQ, as `host:port`. The usual ports are:
  - `http`: `15672`, for example `localhost:15672`
  - `https`: `15671`
  - `amqp`: `5672`, used by default if the port is missing
  - `amqps`: `5671`, used by default if the port is missing

  If the protocol is missing, use the full URL instead, for example `http://localhost:15672`
- Username: username to use when connecting. It can be an environment variable in the form `${VARIABLE_NAME}`
- Password: password to use when connecting. It can be an environment variable in the form `${VARIABLE_NAME}`
- Vhost: virtual host to use when connecting.
- CAFile: path to the certificate used to verify RabbitMQ (see [TLS](#tls))
- ClientCertFile: path to the client certificate (see [TLS](#tls))
- ClientKeyFile: path to the private key of the client certificate (see [TLS](#tls))

Some things to keep in mind when choosing the protocol:
- the messages are counted differently. With `http` and `https` the count includes both the messages ready to be delivered and the ones delivered but not yet acknowledged, with `amqp` and `amqps` only the ones ready to be delivered. This affects when `MinMessages` is reached
- with `http` and `amqp` username and password are sent unencrypted. Use `https` or `amqps` if RabbitMQ is not on the same machine or on a trusted network

#### TLS
These options are used only with `https` and `amqps`. All the files must be in PEM format.

- If the certificate of RabbitMQ is signed by a public authority, no option is needed
- If it is self-signed, set `ca_file` to a copy of that certificate. If it is signed by a private CA, set `ca_file` to the certificate of the CA. When `ca_file` is set, only the certificates in that file are trusted
- If RabbitMQ requires a client certificate, set both `client_cert_file` and `client_key_file`. The key must not be protected by a password. Username and password are still required

The host in the endpoint must be one of the names (SAN) in the certificate of RabbitMQ, otherwise the connection is refused.
### Jobs
These are the actual command that are run when there are the specified number of messages.
Here is their composition (those with an * are required in configuration):
- Name *: identifying name for the job
- Groups: list of groups to associate to the job
- SleepTime *: how much the program should wait to check on RabbitMQ for incoming messages
- SleepIncrement *: how much should the program increase the SleepTime every time there are no messages
- MaxSleep *: what is the maximum amount of sleep time for the program to check on incoming messages
- MinMessages *: minimum number of messages in order to execute the Command (see [Connections](#connections) for how messages are counted)
- WorkingDir: specify the working directory for the command (if used in conjunction with the option User, be sure that user has the right permissions to navigate in the specified directory)
- User: specify a username (linux user) and use it to launch the command. In order for this to work, you need to launch this program as `root`
- Command *: command to launch when the conditions are met (single command for now, no concatenation)
- Spawn: number of jobs to spawn in order to have multiple consumers
- Connection *: Name of the connection to use
- Queue *: name of the queue to interrogate
- ErrorLogPath: path where to store errors/output of the command launched. This is a path to a folder, there the program will create a subfolder of its own.
- ErrorLogMaxKBSize: max size in KB for the error/output file
- ErrorLogMaxFiles: max number of files allowed for error/output. When reached, it will delete the oldest file.
- MaxExecution: max execution time allowed for the command. When reached, it will try to kill the command and reset the execution of the job

## Sample configuration
```JSON
{
  "connections": [
    {
      "name": "default",
      "protocol": "http",
      "endpoint": "localhost:15672",
      "username": "${RABBIT_USER}",
      "password": "${RABBIT_PASSWORD}",
      "vhost": "/"
    },
    {
      "name": "direct",
      "protocol": "amqps",
      "endpoint": "rabbitmq.example.com:5671",
      "username": "${RABBIT_USER}",
      "password": "${RABBIT_PASSWORD}",
      "vhost": "/",
      "ca_file": "/etc/gormq-supervisor/ca.pem",
      "client_cert_file": "/etc/gormq-supervisor/client.pem",
      "client_key_file": "/etc/gormq-supervisor/client.key"
    }
  ],
  "jobs": [
    {
      "name": "job1",
      "groups": ["group1"],
      "sleep_time": 1,
      "sleep_increment": 1,
      "max_sleep": 10,
      "min_messages": 1,
      "working_dir": "./",
      "user": "apache",
      "command": "whoami",
      "spawn": 1,
      "connection": "default",
      "queue": "job1_test",
      "error_log_path": "./",
      "error_log_max_kb_size": 500,
      "error_log_max_files": 5,
      "max_execution": 10
    }
  ]
}
```

## How to run it
After downloading/cloning the repo, you can simply run:

```shell
go run *.go --config ./path_to_json_config --log ./
```

These are the flags available:

| Flag | Description |
|---|---|
| `config` | path to the config file |
| `log` | path to the generic log of the program |
| `port` | specify the port where the service should listen (default `9000`) |
| `testing` | used for testing and avoid calling RabbitMQ |
| `operation` | this program comes with a feeble attempt to "install" it as a service, either as `servicectl` or `initd`. It just means it creates one of two files based on the `installMethod` option. |
| `installMethod` | attempt to install the program as a service. Needs to be `root`. The installation will be "interactive" by default |
| `silent` | attempt to install with default values and will not ask anything when installing |
| `option` | when used in conjunction with `operation` with value `service`, allows you to communicate with the main instance of the service via the specified port. This is used to show "status" of the jobs, pausing them and stopping them. |

I suggest checking the `option` flag and its uses. With that you can pause, restart, check the status and even kill all the jobs.
This is possible for both singular jobs and for a group of jobs.
Here some examples:
```shell
go run *.go --operation service --option status-of job1
```
```shell
go run *.go --operation service --option pause job1
```
```shell
go run *.go --operation service --option unpause job1
```
```shell
go run *.go --operation service --option pause-group group1
```
```shell
go run *.go --operation service --option unpause-all
```

If you install this as the `initd` method you don't need to run the program itself, but you can simply run
```shell
service gormq-supervisor status
```
this will be the same with all the options available. If you used `systemctl`, sorry no can do.

## How to build it
If you want to build this program, this is the minimum command:
```shell
CGO_ENABLED=0 go build -ldflags "-X main.commit=v0.x-$(git rev-parse --short HEAD)" -o ./path/to/output/gormq-supervisor ./cmd/main
```
I suggest specifying also the distribution and architecture.
