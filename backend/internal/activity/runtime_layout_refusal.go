// Source: docklet-next/issues/406
// Revision: 6e3afa6a78f4f60ffd74858d9a1eaefbb1b73bda
// Retrieved: 2026-11-12
// License: Apache-2.0
// Deviations: Original typed target refusal for stack layouts updates cannot load. #833: stack root for a COMPOSE_FILE base in a subfolder.

package activity

import (
	"errors"

	imageDTO "github.com/florianfinn/docklet-next/types/image"
)

const runtimeLayoutUnsupported = "update.image-binding-unsupported"

// runtimeTargetFailure keeps an agent's layout refusal for image updates and
// restores (agents before #833 refuse a COMPOSE_FILE base in a subfolder);
// other operations keep runtime.target-unavailable without the relayed problem.
func runtimeTargetFailure(op RuntimeOperation, err error) error {
	var problem *imageDTO.OperationError
	relayed := errors.As(err, &problem) && problem.Problem.Code == runtimeLayoutUnsupported
	if runtimeImageOperation(op) && relayed {
		return problem
	}
	if relayed {
		err = errors.New(err.Error())
	}
	return &RuntimeTargetError{Code: "runtime.target-unavailable", Cause: err}
}
