// Source: docklet-next/issues/318
// Revision: 1e13c0e4d6fc576a464fa92b145063016c27a1c2
// Retrieved: 2026-10-31
// License: Apache-2.0
// Deviations: Original status-first Direct restart acknowledgement transport; M64 contract header and acknowledgement body on Direct and Edge.

package proxy

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"strconv"

	"github.com/florianfinn/docklet-next/backend/pkg/remenv"
	"github.com/florianfinn/docklet-next/backend/pkg/utils/httpx"
	activitytypes "github.com/florianfinn/docklet-next/types/activity"
	"github.com/florianfinn/docklet-next/types/contract"
	dto "github.com/florianfinn/docklet-next/types/environment"
)

// ExecuteRestart acknowledges a received 202 before reading optional body evidence.
// Edge delivers one complete response frame, so its normal transport owns that boundary.
// Both carry the hub contract header; the body only when acknowledge is set.
func (s *Service) ExecuteRestart(ctx context.Context, target *Target, acknowledge bool) (*remenv.Response, error) {
	if target == nil {
		return nil, errors.New("remote environment target is required")
	}
	const path = "/api/system/agent/restart"
	var body []byte
	if acknowledge {
		var err error
		if body, err = json.Marshal(dto.AgentRestartBody{AcknowledgeBackupStateUnknown: true}); err != nil {
			return nil, err
		}
	}
	if s.accessCheck != nil {
		checked, cancel, err := s.accessCheck(ctx, target.id, target.accessToken, http.MethodPost, path)
		if err != nil {
			return nil, err
		}
		defer cancel()
		ctx = checked
	}
	request, err := buildRemoteRequestInternal(target, http.MethodPost, path, body, map[string]string{activitytypes.RuntimeHubContractHeader: strconv.Itoa(contract.AgentHubVersion)})
	if err != nil {
		return nil, err
	}
	if target.isEdge {
		ctx, cancel := s.Context(ctx)
		defer cancel()
		return s.client.Do(ctx, request)
	}
	outbound, err := http.NewRequestWithContext(ctx, http.MethodPost, request.URL, bytes.NewReader(body))
	if err != nil {
		return nil, err
	}
	for key, value := range request.Headers {
		outbound.Header.Set(key, value)
	}
	response, err := httpx.WithoutRedirects(s.httpClient).Do(outbound)
	if err != nil {
		return nil, &remenv.TransportError{Err: err}
	}
	defer response.Body.Close()
	result := &remenv.Response{StatusCode: response.StatusCode}
	if response.StatusCode == http.StatusAccepted {
		return result, nil
	}
	result.Body, err = io.ReadAll(io.LimitReader(response.Body, (16<<10)+1))
	if err != nil {
		return result, &remenv.TransportError{Err: err}
	}
	return result, nil
}
