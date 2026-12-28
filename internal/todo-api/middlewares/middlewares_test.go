package middlewares

import (
	"net/http/httptest"
	"testing"

	"ds-test/internal/todo-api/config"

	"github.com/gofiber/fiber/v3"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestSetupMiddlewares_DoesNotPanic(t *testing.T) {
	app := fiber.New()

	assert.NotPanics(t, func() {
		SetupMiddlewares(app)
	})
}

func TestNormalizeOrigin(t *testing.T) {
	tests := []struct {
		origin string
		want   string
	}{
		{origin: "http://example.com:80", want: "http://example.com"},
		{origin: "https://example.com:443", want: "https://example.com"},
		{origin: "http://example.com:8080", want: "http://example.com:8080"},
		{origin: "https://example.com:8443", want: "https://example.com:8443"},
		{origin: "http://example.com:080", want: "http://example.com"},
		{origin: "https://example.com:0443", want: "https://example.com"},
		{origin: "http://example.com:08080", want: "http://example.com:8080"},
		{origin: "https://münchen.de", want: "https://xn--mnchen-3ya.de"},
		{origin: "https://münchen.de:8443", want: "https://xn--mnchen-3ya.de:8443"},
		{origin: "http://[0:0:0:0:0:0:0:1]", want: "http://[::1]"},
		{origin: "http://[2001:0db8:0000:0000:0000:ff00:0042:8329]:8080", want: "http://[2001:db8::ff00:42:8329]:8080"},
		{origin: "*", want: "*"},
	}

	for _, tc := range tests {
		assert.Equal(t, tc.want, normalizeOrigin(tc.origin))
	}
}

func TestCORSDisabledWithoutConfiguredOrigins(t *testing.T) {
	oldAllowedOrigins := config.ALLOWED_ORIGINS
	t.Cleanup(func() {
		config.ALLOWED_ORIGINS = oldAllowedOrigins
	})
	config.ALLOWED_ORIGINS = ""

	app := fiber.New()
	SetupMiddlewareCORS(app)
	app.Get("/", func(c fiber.Ctx) error {
		return c.SendString("OK")
	})

	req := httptest.NewRequest("GET", "/", nil)
	req.Header.Set("Origin", "https://example.com")
	resp, err := app.Test(req)
	require.NoError(t, err)
	defer resp.Body.Close()

	assert.Equal(t, 200, resp.StatusCode)
	assert.Empty(t, resp.Header.Get("Access-Control-Allow-Origin"))
}

func TestCORSAllowsConfiguredDefaultPortOrigin(t *testing.T) {
	oldAllowedOrigins := config.ALLOWED_ORIGINS
	t.Cleanup(func() {
		config.ALLOWED_ORIGINS = oldAllowedOrigins
	})
	config.ALLOWED_ORIGINS = "http://example.com:80"

	app := fiber.New()
	SetupMiddlewareCORS(app)
	app.Get("/", func(c fiber.Ctx) error {
		return c.SendString("OK")
	})

	req := httptest.NewRequest("GET", "/", nil)
	req.Header.Set("Origin", "http://example.com")
	resp, err := app.Test(req)
	require.NoError(t, err)
	defer resp.Body.Close()

	assert.Equal(t, "http://example.com", resp.Header.Get("Access-Control-Allow-Origin"))
}

func TestCORSAllowsConfiguredZeroPaddedPort(t *testing.T) {
	oldAllowedOrigins := config.ALLOWED_ORIGINS
	t.Cleanup(func() {
		config.ALLOWED_ORIGINS = oldAllowedOrigins
	})
	config.ALLOWED_ORIGINS = "http://example.com:08080"

	app := fiber.New()
	SetupMiddlewareCORS(app)
	app.Get("/", func(c fiber.Ctx) error {
		return c.SendString("OK")
	})

	req := httptest.NewRequest("GET", "/", nil)
	req.Header.Set("Origin", "http://example.com:8080")
	resp, err := app.Test(req)
	require.NoError(t, err)
	defer resp.Body.Close()

	assert.Equal(t, "http://example.com:8080", resp.Header.Get("Access-Control-Allow-Origin"))
}

func TestCORSAllowsConfiguredExpandedIPv6OriginAsCompressed(t *testing.T) {
	oldAllowedOrigins := config.ALLOWED_ORIGINS
	t.Cleanup(func() {
		config.ALLOWED_ORIGINS = oldAllowedOrigins
	})
	config.ALLOWED_ORIGINS = "http://[0:0:0:0:0:0:0:1]:8080"

	app := fiber.New()
	SetupMiddlewareCORS(app)
	app.Get("/", func(c fiber.Ctx) error {
		return c.SendString("OK")
	})

	req := httptest.NewRequest("GET", "/", nil)
	req.Header.Set("Origin", "http://[::1]:8080")
	resp, err := app.Test(req)
	require.NoError(t, err)
	defer resp.Body.Close()

	assert.Equal(t, "http://[::1]:8080", resp.Header.Get("Access-Control-Allow-Origin"))
}

func TestCORSAllowsConfiguredUnicodeOriginAsPunycode(t *testing.T) {
	oldAllowedOrigins := config.ALLOWED_ORIGINS
	t.Cleanup(func() {
		config.ALLOWED_ORIGINS = oldAllowedOrigins
	})
	config.ALLOWED_ORIGINS = "https://münchen.de"

	app := fiber.New()
	SetupMiddlewareCORS(app)
	app.Get("/", func(c fiber.Ctx) error {
		return c.SendString("OK")
	})

	req := httptest.NewRequest("GET", "/", nil)
	req.Header.Set("Origin", "https://xn--mnchen-3ya.de")
	resp, err := app.Test(req)
	require.NoError(t, err)
	defer resp.Body.Close()

	assert.Equal(t, "https://xn--mnchen-3ya.de", resp.Header.Get("Access-Control-Allow-Origin"))
}
