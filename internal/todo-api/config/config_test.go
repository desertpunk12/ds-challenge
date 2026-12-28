package config

import (
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func restoreGlobals(t *testing.T) {
	t.Helper()
	oldIsProd := IS_PROD
	oldAllowedOrigins := ALLOWED_ORIGINS
	t.Cleanup(func() {
		IS_PROD = oldIsProd
		ALLOWED_ORIGINS = oldAllowedOrigins
	})
}

func TestLoadAllConfig_RejectsWildcardOriginInProduction(t *testing.T) {
	restoreGlobals(t)
	t.Setenv("IS_PROD", "true")
	t.Setenv("ALLOWED_ORIGINS", "*")

	err := LoadAllConfig()

	require.Error(t, err)
	assert.Contains(t, err.Error(), "must not contain a wildcard")
}

func TestLoadAllConfig_RejectsSubdomainWildcardOriginInProduction(t *testing.T) {
	restoreGlobals(t)
	t.Setenv("IS_PROD", "true")
	t.Setenv("ALLOWED_ORIGINS", "https://*.example.com")

	err := LoadAllConfig()

	require.Error(t, err)
	assert.Contains(t, err.Error(), "must not contain a wildcard")
}

func TestLoadAllConfig_AllowsEmptyOriginsInProduction(t *testing.T) {
	restoreGlobals(t)
	t.Setenv("IS_PROD", "true")
	t.Setenv("ALLOWED_ORIGINS", "")

	err := LoadAllConfig()

	require.NoError(t, err)
	assert.Empty(t, ALLOWED_ORIGINS)
}

func TestLoadAllConfig_AllowsExplicitOriginsInProduction(t *testing.T) {
	restoreGlobals(t)
	t.Setenv("IS_PROD", "true")
	t.Setenv("ALLOWED_ORIGINS", "https://example.com")

	err := LoadAllConfig()

	require.NoError(t, err)
	assert.Equal(t, "https://example.com", ALLOWED_ORIGINS)
}
