package instance

import (
	"fmt"

	"tarantool-operator/pkg/sdk/cluster"
	"tarantool-operator/pkg/sdk/platform"
)

const AnnotationDiscoverGen = platform.AnnDiscoverGeneration

func discoverReadyGate(ready bool) (DiscoverResult, bool) {
	if ready {
		return DiscoverResult{}, false
	}
	return DiscoverResult{Message: msgSkipDiscoverUntilReady}, true
}

func discoverGenerationGate(h *cluster.Handle) (string, DiscoverResult, bool) {
	gen := fmt.Sprintf("%d", h.Object.GetGeneration())
	if a := h.Object.GetAnnotations(); a != nil && a[AnnotationDiscoverGen] == gen {
		return gen, DiscoverResult{Message: msgDiscoverAlreadyAppliedForGeneration}, true
	}
	return gen, DiscoverResult{}, false
}

// discoverPreamble applies ready/generation gates shared by runtime discover.
func discoverPreamble(h *cluster.Handle, ready bool) (string, DiscoverResult, bool) {
	if res, skip := discoverReadyGate(ready); skip {
		return "", res, true
	}
	gen, res, skip := discoverGenerationGate(h)
	if skip {
		return "", res, true
	}
	return gen, DiscoverResult{}, false
}
