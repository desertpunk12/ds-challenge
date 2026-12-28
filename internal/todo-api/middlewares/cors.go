package middlewares

import (
	"net"
	"net/netip"
	"net/url"
	"strconv"
	"strings"

	"ds-test/internal/todo-api/config"

	"github.com/gofiber/fiber/v3"
	"github.com/gofiber/fiber/v3/middleware/cors"
	"golang.org/x/net/idna"
)

func SetupMiddlewareCORS(app *fiber.App) {
	if strings.TrimSpace(config.ALLOWED_ORIGINS) == "" {
		return
	}

	origins := strings.Split(config.ALLOWED_ORIGINS, ",")
	for i, origin := range origins {
		origins[i] = normalizeOrigin(strings.TrimSpace(origin))
	}

	app.Use(cors.New(cors.Config{
		AllowCredentials: false,
		AllowOrigins:     origins,
		AllowHeaders:     []string{"Origin", "Content-Type", "Accept", "Accept-Language", "Content-Length"},
	}))
}

func normalizeOrigin(origin string) string {
	parsed, err := url.Parse(origin)
	if err != nil || parsed.Host == "" {
		return origin
	}

	host := parsed.Hostname()
	if strings.Contains(host, ":") {
		if addr, err := netip.ParseAddr(host); err == nil {
			host = addr.String()
		}
	} else if asciiHost, err := idna.Lookup.ToASCII(host); err == nil {
		host = asciiHost
	}

	port := parsed.Port()
	if portNumber, err := strconv.Atoi(port); err == nil {
		port = strconv.Itoa(portNumber)
	}
	isDefaultPort := (parsed.Scheme == "http" && port == "80") ||
		(parsed.Scheme == "https" && port == "443")
	if port != "" && !isDefaultPort {
		parsed.Host = net.JoinHostPort(host, port)
	} else {
		if strings.Contains(host, ":") {
			host = "[" + host + "]"
		}
		parsed.Host = host
	}
	return parsed.String()
}
