// Package product holds optional TDB-private Handle.Product extensions.
// SDK never imports this; only operators/tarantool type-asserts Handle.Product.
package product

// Extensions is the opaque TDB bag on cluster.Handle.Product.
// Keep platform-shared fields out of here — put them on Plat/Config/Ops.
type Extensions struct {
	// SpacesEnabled mirrors Spec.Spaces when product addons need a typed view
	// without re-reading the Kind in SDK packages.
	SpacesEnabled bool
}
