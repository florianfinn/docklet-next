// Source: docklet-next/docs/design/runtime-control.md
// Revision: d4229b124f079376c959142b63235f6a739be2a9711e0228ec5a63ab552f8cf0
// Retrieved: 2026-10-19
// License: Apache-2.0
// Deviations: Runtime capture ownership and bounded whole-drain wait; no socket output.

package activity

import (
	"context"
	"encoding/json/v2"
	"errors"
	"io"
	"time"

	activitylib "github.com/florianfinn/docklet-next/backend/pkg/libarcane/activity"
	containerDTO "github.com/florianfinn/docklet-next/types/container"
	imageDTO "github.com/florianfinn/docklet-next/types/image"
)

// The finite queue has 128 entries plus an active batch and a final tail. Six
// 10-second appends cover that backlog after producers join. This is a wait
// budget, never proof that a context-ignoring appender has stopped.
const runtimeOutputDrainWait = 60 * time.Second

func (s *RuntimeService) captureInternal(ctx context.Context, id string) (*activitylib.Writer, error) {
	return activitylib.NewRuntimeWriter(ctx, s.outputAppender, id, "")
}

// SDKs can return their only diagnostic as an error without writing progress.
// Keep that diagnostic and its typed reason in the same bounded capture.
func runtimeCaptureFailureInternal(output *activitylib.Writer, workflowErr error) error {
	if workflowErr == nil {
		return nil
	}
	output.Flush() // Seal any unterminated progress line before the error frame.
	frame := struct {
		Error string `json:"error"`
		Code  string `json:"code,omitempty"`
	}{Error: workflowErr.Error()}
	var imageProblem *imageDTO.OperationError
	var containerProblem *containerDTO.Problem
	var targetProblem *RuntimeTargetError
	switch {
	case errors.As(workflowErr, &targetProblem):
		frame.Code = targetProblem.Code
	case errors.As(workflowErr, &imageProblem):
		frame.Code = imageProblem.Problem.Code
	case errors.As(workflowErr, &containerProblem):
		frame.Code = containerProblem.Code
	}
	if err := json.MarshalWrite(output, frame); err != nil {
		return err
	}
	_, err := io.WriteString(output, "\n")
	return err
}

func runtimeFinishOutputInternal(ctx context.Context, output *activitylib.Writer) error {
	wait, cancel := context.WithTimeout(context.WithoutCancel(ctx), runtimeOutputDrainWait)
	defer cancel()
	err := output.Finish(wait)
	// The owner remains live even beyond the wait budget. Go cannot kill an
	// appender ignoring its context; actual join is required before settlement.
	<-output.Done()
	return errors.Join(err, output.Finish(context.WithoutCancel(ctx)))
}
