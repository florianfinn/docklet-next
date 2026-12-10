// Source: docklet-next/issues/772
// Revision: 8ae3c7ebff23ff3a66ff61ced6190b4097ed438b
// Retrieved: 2026-12-09
// License: Apache-2.0
// Deviations: Original producer failure frame regression tests.

package activity

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	containerDTO "github.com/florianfinn/docklet-next/types/container"
	"io"
	"os"
	"testing"

	activitytypes "github.com/florianfinn/docklet-next/types/activity"
	imageDTO "github.com/florianfinn/docklet-next/types/image"
	"github.com/stretchr/testify/require"
)

func TestRuntimeFailureFramesMatchProducerFixture(t *testing.T) {
	frames := []string{}
	for _, failure := range []error{imageDTO.Failure("update.target-changed", 409), errors.New("synthetic uncoded failure")} {
		f := b2Fixture(t, t.Context(), func(context.Context, RuntimeCommand, io.Writer) error { return failure })
		command := f.command()
		admitted, err := f.service.Admit(t.Context(), command)
		require.NoError(t, err)
		_, err = f.service.WaitLocal(t.Context(), b2Ref(command, admitted.ActivityID))
		require.NoError(t, err)
		detail, err := f.store.svc.GetActivityDetail(t.Context(), "0", admitted.ActivityID, 100)
		require.NoError(t, err)
		require.Len(t, detail.Output, 1)
		require.Equal(t, "stderr", detail.Output[0].Stream)
		require.Equal(t, activitytypes.MessageLevelError, detail.Output[0].Level)
		frames = append(frames, detail.Output[0].Text)
	}
	var coded map[string]string
	require.NoError(t, json.Unmarshal([]byte(frames[0]), &coded))
	require.Equal(t, "update.target-changed", coded["code"])
	actual, err := json.MarshalIndent(frames, "", "  ")
	require.NoError(t, err)
	golden, err := os.ReadFile("../../../web/src/features/activity/testdata/runtime-failure-frames.json")
	require.NoError(t, err)
	require.Equal(t, string(golden), string(append(actual, '\n')))
}

func TestRuntimeFailureFramesPreserveWrappedTypedCodes(t *testing.T) {
	for _, failure := range []error{
		imageDTO.Failure("compose.env-attribution-unavailable", 503),
		&containerDTO.Problem{Code: "container.origin-locked", Status: 409},
		&RuntimeTargetError{Code: "runtime.target-changed", Cause: imageDTO.Failure("update.invalid-target", 409)},
	} {
		t.Run(failure.Error(), func(t *testing.T) {
			f := b2Fixture(t, t.Context(), func(context.Context, RuntimeCommand, io.Writer) error {
				return fmt.Errorf("workflow failed: %w", failure)
			})
			command := f.command()
			admitted, err := f.service.Admit(t.Context(), command)
			require.NoError(t, err)
			_, err = f.service.WaitLocal(t.Context(), b2Ref(command, admitted.ActivityID))
			require.NoError(t, err)
			detail, err := f.store.svc.GetActivityDetail(t.Context(), "0", admitted.ActivityID, 100)
			require.NoError(t, err)
			require.Len(t, detail.Output, 1)
			var frame map[string]string
			require.NoError(t, json.Unmarshal([]byte(detail.Output[0].Text), &frame))
			expected := "runtime.target-changed"
			if problem, ok := failure.(*imageDTO.OperationError); ok {
				expected = problem.Problem.Code
			}
			if problem, ok := failure.(*containerDTO.Problem); ok {
				expected = problem.Code
			}
			require.Equal(t, expected, frame["code"])
		})
	}
}
