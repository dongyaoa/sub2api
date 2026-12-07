package middleware

import (
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/Wei-Shaw/sub2api/internal/config"
	"github.com/gin-gonic/gin"
	"github.com/stretchr/testify/require"
)

func TestVideoCORSDoesNotGrantAccessToOtherAPIs(t *testing.T) {
	engine := gin.New()
	engine.Use(CORS(config.CORSConfig{VideoAllowedOrigins: []string{"https://canvas.best"}}))
	engine.NoRoute(func(c *gin.Context) { c.Status(http.StatusNotFound) })
	for _, tc := range []struct {
		path, method, origin string
		allowed              bool
	}{
		{"/v1/videos", "POST", "https://canvas.best", true},
		{"/v1/videos/video_yy_test/content", "GET", "https://canvas.best", true},
		{"/v1/models", "GET", "https://canvas.best", true},
		{"/v1/models/seedance-2.5-flash?video_studio=1", "GET", "https://canvas.best", true},
		{"/v1/models/seedance-2.5-flash", "GET", "https://canvas.best", false},
		{"/v1/models/not/a/model?video_studio=1", "GET", "https://canvas.best", false},
		{"/v1/videos", "DELETE", "https://canvas.best", false},
		{"/v1/chat/completions", "POST", "https://canvas.best", false},
		{"/api/v1/admin/accounts", "GET", "https://canvas.best", false},
		{"/v1/videos", "POST", "https://unknown.example", false},
	} {
		w := httptest.NewRecorder()
		req := httptest.NewRequest(http.MethodOptions, tc.path, nil)
		req.Header.Set("Origin", tc.origin)
		req.Header.Set("Access-Control-Request-Method", tc.method)
		req.Header.Set("Access-Control-Request-Headers", "authorization,content-type")
		engine.ServeHTTP(w, req)
		if tc.allowed {
			require.Equal(t, http.StatusNoContent, w.Code)
			require.Equal(t, tc.origin, w.Header().Get("Access-Control-Allow-Origin"))
			require.Contains(t, w.Header().Get("Access-Control-Allow-Headers"), "Authorization")
		} else {
			require.Equal(t, http.StatusForbidden, w.Code)
			require.Empty(t, w.Header().Get("Access-Control-Allow-Origin"))
		}
		require.Empty(t, w.Header().Get("Access-Control-Allow-Credentials"))
	}
}
