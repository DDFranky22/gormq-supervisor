package connection

import (
	"os"
	"strings"
)

type ConnectionConfig struct {
	Name           string `json:"name"`
	Protocol       string `json:"protocol"`
	Endpoint       string `json:"endpoint"`
	Username       string `json:"username"`
	Password       string `json:"password"`
	Vhost          string `json:"vhost"`
	CAFile         string `json:"ca_file"`
	ClientCertFile string `json:"client_cert_file"`
	ClientKeyFile  string `json:"client_key_file"`
}

func (connectionConfig *ConnectionConfig) ReplaceEnvVariables() *ConnectionConfig {
	connectionConfig.Username = replaceEnvVar(connectionConfig.Username)
	connectionConfig.Password = replaceEnvVar(connectionConfig.Password)
	return connectionConfig
}

func replaceEnvVar(envVarName string) string {
	if strings.HasPrefix(envVarName, "${") && strings.HasSuffix(envVarName, "}") {
		var trimmedValue string = strings.TrimLeft(strings.TrimRight(envVarName, "}"), "${")
		return os.Getenv(trimmedValue)
	}
	return envVarName
}
