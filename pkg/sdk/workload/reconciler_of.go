package workload

// ReconcilerOf returns the *Reconciler behind a workload Ensurer.
//
// The pipeline needs the concrete Reconciler for the recovery, config and
// post-config phases. Callers pass either a *Reconciler or a *ClusterEnsurer,
// which wraps one and runs only the cluster-wide workloads. Any other value
// yields nil, and those phases are skipped.
func ReconcilerOf(ensurer any) *Reconciler {
	switch e := ensurer.(type) {
	case *Reconciler:
		return e
	case *ClusterEnsurer:
		if e == nil {
			return nil
		}
		return e.Reconciler
	default:
		return nil
	}
}
