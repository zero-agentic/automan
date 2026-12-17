package mcp

import (
	"slices"
	"testing"

	"github.com/zero-agentic/automan/internal/gateway"
	"github.com/zero-agentic/automan/internal/rpa/spec"
)

// The RPA command catalog holds phone_batch's values and limits itself, as
// spec does not import gateway: they must stay the gateway's.
func TestCatalogMatchesGateway(t *testing.T) {
	if !slices.Equal(spec.Roles, gateway.RoleNames()) {
		t.Errorf("spec.Roles = %v, gateway = %v", spec.Roles, gateway.RoleNames())
	}
	if !slices.Equal(spec.Keys, gateway.KeyNames()) {
		t.Errorf("spec.Keys = %v, gateway = %v", spec.Keys, gateway.KeyNames())
	}
	if !slices.Equal(spec.Directions, directions) {
		t.Errorf("spec.Directions = %v, phone_batch = %v", spec.Directions, directions)
	}
	if spec.MinScale != gateway.MinPinchScale || spec.MaxScale != gateway.MaxPinchScale {
		t.Errorf("spec scale %g-%g, gateway %g-%g", spec.MinScale, spec.MaxScale, gateway.MinPinchScale, float64(gateway.MaxPinchScale))
	}
	if spec.MaxOps != gateway.MaxBatchSteps {
		t.Errorf("spec.MaxOps = %d, gateway = %d", spec.MaxOps, gateway.MaxBatchSteps)
	}
	if spec.MaxSwipes != gateway.MaxUntilSwipes {
		t.Errorf("spec.MaxSwipes = %d, gateway = %d", spec.MaxSwipes, gateway.MaxUntilSwipes)
	}
	if spec.MaxTimeoutMS != gateway.MaxWaitFor.Milliseconds() {
		t.Errorf("spec.MaxTimeoutMS = %d, gateway = %d", spec.MaxTimeoutMS, gateway.MaxWaitFor.Milliseconds())
	}
	if !slices.Equal(spec.Rotations, rotations) || !slices.Equal(spec.Appearances, appearances) || !slices.Equal(spec.Folds, folds) || !slices.Equal(spec.DeviceResets, deviceResets) {
		t.Errorf("spec device values %v %v %v, phone_device %v %v %v", spec.Rotations, spec.Appearances, spec.DeviceResets, rotations, appearances, deviceResets)
	}
	for _, tool := range spec.Tools() {
		if !slices.Contains(stepTools, tool) {
			t.Errorf("phone_batch takes no tool %q", tool)
		}
	}
}
