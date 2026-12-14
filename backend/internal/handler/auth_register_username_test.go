//go:build unit

package handler

import (
	"bytes"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/gin-gonic/gin"
	"github.com/stretchr/testify/require"
)

func TestRegisterRejectsInvalidUsernameBeforeCaptcha(t *testing.T) {
	for _, name := range []string{"", "   ", "\u200b", "a\x00b", strings.Repeat("名", 34)} {
		body := map[string]string{"email": "test@example.com", "password": "123456"}
		if name != "" {
			body["username"] = name
		}
		payload, err := json.Marshal(body)
		require.NoError(t, err)
		response := httptest.NewRecorder()
		c, _ := gin.CreateTestContext(response)
		c.Request = httptest.NewRequest(http.MethodPost, "/api/v1/auth/register", bytes.NewReader(payload))
		(&AuthHandler{}).Register(c)
		require.Equal(t, http.StatusBadRequest, response.Code)
		require.Contains(t, response.Body.String(), "username")
	}
}
