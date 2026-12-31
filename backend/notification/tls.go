package notification

import (
	"crypto/tls"
	"errors"
	"net/url"
	"strings"

	"opsseek/backend/internal/clienttls"
)

func TLSEndpoint(kind string) string {
	switch kind {
	case "webhook":
		return "url"
	case "lark", "msteams":
		return "webhook_url"
	case "matrix":
		return "home_server"
	case "bark", "rocketchat":
		return "server_url"
	}
	return ""
}

var tlsKeys = []string{"tls_ca", "tls_cert", "tls_key", "tls_insecure"}

func ClearTLS(config map[string]string) {
	for _, k := range tlsKeys {
		delete(config, k)
	}
}

func TLSConfig(kind string, config map[string]string) (*tls.Config, error) {
	insecure := config["tls_insecure"]
	if insecure != "" && insecure != "true" && insecure != "false" {
		return nil, errors.New("TLS 校验选项无效")
	}
	if insecure != "true" && config["tls_ca"] == "" && config["tls_cert"] == "" && config["tls_key"] == "" {
		return nil, nil
	}
	endpoint := TLSEndpoint(kind)
	u, err := url.Parse(config[endpoint])
	if endpoint == "" || err != nil || !strings.EqualFold(u.Scheme, "https") || u.Hostname() == "" || u.User != nil {
		return nil, errors.New("TLS 客户端配置需要 HTTPS 服务地址")
	}
	if (config["tls_cert"] == "") != (config["tls_key"] == "") {
		return nil, errors.New("请同时提供客户端证书和私钥")
	}
	cfg, err := clienttls.Config(insecure == "true", config)
	if err != nil || cfg == nil {
		return nil, errors.New("TLS 证书或私钥无效，请检查格式及证书与私钥是否匹配")
	}
	return cfg, nil
}
