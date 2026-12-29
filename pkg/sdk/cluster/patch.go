package cluster

import (
	"context"
	"fmt"

	"sigs.k8s.io/controller-runtime/pkg/client"
)

// DeepCopyForPatch returns a deep copy of obj for use as a client.MergeFrom base.
func DeepCopyForPatch(obj client.Object) (client.Object, error) {
	cp, ok := obj.DeepCopyObject().(client.Object)
	if !ok {
		return nil, fmt.Errorf("cluster: DeepCopyObject is not client.Object: %T", obj)
	}
	return cp, nil
}

// PatchAnnotation merges a single annotation key onto obj.
func PatchAnnotation(ctx context.Context, c client.Client, obj client.Object, key, value string) error {
	base, err := DeepCopyForPatch(obj)
	if err != nil {
		return err
	}
	ann := obj.GetAnnotations()
	if ann == nil {
		ann = map[string]string{}
	} else {
		ann = copyStringMap(ann)
	}
	ann[key] = value
	obj.SetAnnotations(ann)
	return c.Patch(ctx, obj, client.MergeFrom(base))
}

// PatchHandleAnnotation merges a single annotation key onto h.Object.
func PatchHandleAnnotation(ctx context.Context, c client.Client, h *Handle, key, value string) error {
	if h == nil || h.Object == nil {
		return fmt.Errorf("cluster: handle required")
	}
	return PatchAnnotation(ctx, c, h.Object, key, value)
}

// RemoveAnnotation deletes key from obj annotations when present.
func RemoveAnnotation(ctx context.Context, c client.Client, obj client.Object, key string) error {
	base, err := DeepCopyForPatch(obj)
	if err != nil {
		return err
	}
	anns := obj.GetAnnotations()
	if anns == nil {
		return nil
	}
	cp := make(map[string]string, len(anns)-1)
	for k, v := range anns {
		if k == key {
			continue
		}
		cp[k] = v
	}
	obj.SetAnnotations(cp)
	return c.Patch(ctx, obj, client.MergeFrom(base))
}

// RemoveHandleAnnotation deletes key from h.Object annotations when present.
func RemoveHandleAnnotation(ctx context.Context, c client.Client, h *Handle, key string) error {
	if h == nil || h.Object == nil {
		return fmt.Errorf("cluster: handle required")
	}
	return RemoveAnnotation(ctx, c, h.Object, key)
}

func copyStringMap(in map[string]string) map[string]string {
	out := make(map[string]string, len(in))
	for k, v := range in {
		out[k] = v
	}
	return out
}
