package routes

import (
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/Wei-Shaw/sub2api/internal/handler"
	"github.com/Wei-Shaw/sub2api/internal/server/middleware"
	"github.com/gin-gonic/gin"
	"github.com/stretchr/testify/require"
)

func TestModelSquareDeepSeekToolsRouteRequiresJWT(t *testing.T) {
	gin.SetMode(gin.TestMode)
	router := gin.New()
	h := &handler.Handlers{
		Admin:            &handler.AdminHandlers{},
		AvailableChannel: handler.NewAvailableChannelHandler(nil, nil, nil),
	}
	authCalls := 0
	auth := middleware.JWTAuthMiddleware(func(c *gin.Context) {
		authCalls++
		c.AbortWithStatus(http.StatusUnauthorized)
	})
	audit := middleware.AuditLogMiddleware(func(c *gin.Context) { c.Next() })
	RegisterUserRoutes(router.Group("/api/v1"), h, auth, audit, nil, nil)
	w := httptest.NewRecorder()
	router.ServeHTTP(w, httptest.NewRequest(http.MethodGet, "/api/v1/model-square/deepseek-tools", nil))
	require.Equal(t, http.StatusUnauthorized, w.Code)
	require.Equal(t, 1, authCalls)
}
