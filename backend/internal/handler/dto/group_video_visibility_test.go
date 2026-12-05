package dto

import (
	"encoding/json"
	"testing"

	"github.com/Wei-Shaw/sub2api/internal/service"
	"github.com/stretchr/testify/require"
)

func TestLegacyVideoProviderIsAdminOnly(t *testing.T) {
	group := &service.Group{ID: 2, VideoProvider: service.GroupVideoProviderYY2Official}
	for _, view := range []*Group{GroupFromService(group), GroupFromServiceShallow(group)} {
		data, err := json.Marshal(view)
		require.NoError(t, err)
		require.NotContains(t, string(data), "video_provider")
		require.NotContains(t, string(data), service.GroupVideoProviderYY2Official)
	}
	data, err := json.Marshal(GroupFromServiceAdmin(group))
	require.NoError(t, err)
	require.Contains(t, string(data), service.GroupVideoProviderYY2Official)
}
