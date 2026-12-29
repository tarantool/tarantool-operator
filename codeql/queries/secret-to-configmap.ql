/**
 * @name Secret bytes written to ConfigMap (operator taint)
 * @description Flags flows from Kubernetes Secret .Data / credential resolution
 *              into ConfigMap .Data — passwords must stay in Secrets only.
 * @kind path-problem
 * @problem.severity error
 * @id tdb/secret-to-configmap
 * @tags security
 *       external/cwe/cwe-522
 */

import go
import semmle.go.dataflow.TaintTracking

/** Source: reading credential material from a Secret or []byte secret field. */
class SecretSource extends DataFlow::Node {
  SecretSource() {
    exists(DataFlow::CallNode call, DataFlow::FunctionNode fn |
      fn.hasQualifiedName("sigs.k8s.io/controller-runtime/pkg/client", "Client") and
      fn.getName().matches("Get") and
      call = fn.getACall() and
      this = call.getResult(0)
    )
    or
    exists(DataFlow::FieldReadNode read |
      read.getField().hasName("Data") and
      read.getBase().getType().getUnderlyingType*() instanceof MapType and
      this = read
    )
    or
    exists(DataFlow::CallNode call |
      call.getTarget().hasQualifiedName(
        "tarantool-operator/pkg/sdk/config",
        "ResolveClientPassword"
      ) and
      this = call
    )
  }
}

/** Sink: ConfigMap data map assignment or CreateOrUpdate callback writing config.yml. */
class ConfigMapSink extends DataFlow::Node {
  ConfigMapSink() {
    exists(DataFlow::FieldWriteNode write |
      write.getField().hasName("Data") and
      write.getWrittenExpr().getType().getUnderlyingType*() instanceof MapType and
      this = write.getWrittenExpr()
    )
    or
    exists(DataFlow::MapWriteNode mw |
      mw.getMapKey().(StringLiteral).getValue().matches("%config%") and
      this = mw.getWrittenExpr()
    )
  }
}

class SecretToConfigMapConfig extends TaintTracking::Configuration {
  SecretToConfigMapConfig() { this = "SecretToConfigMapConfig" }

  override predicate isSource(DataFlow::Node source) { source instanceof SecretSource }

  override predicate isSink(DataFlow::Node sink) { sink instanceof ConfigMapSink }

  /** Ignore test-only paths. */
  override predicate isBarrier(DataFlow::Node node) {
    node.getFile().getRelativePath().matches("%_test.go")
  }
}

from SecretToConfigMapConfig cfg, DataFlow::PathNode source, DataFlow::PathNode sink
where cfg.hasFlowPath(source, sink)
select sink.getNode(), source, sink,
  "Credential/secret data may reach ConfigMap without sanitization.", source, sink
