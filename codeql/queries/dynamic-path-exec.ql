/**
 * @name Dynamic path in os/exec or os.ReadFile
 * @description User/CR-controlled strings flowing into exec or file read.
 * @kind path-problem
 * @problem.severity warning
 * @id tdb/dynamic-path-exec
 */

import go
import semmle.go.dataflow.TaintTracking

class ExternalStringSource extends DataFlow::Node {
  ExternalStringSource() {
    exists(DataFlow::ParameterNode p |
      p.getType().getUnderlyingType*() instanceof StringType and
      p.getEnclosingFunction().getName().matches("%Reconcile%") and
      this = p
    )
    or
    exists(DataFlow::CallNode call |
      call.getTarget().hasQualifiedName("flag", "String") and
      this = call
    )
  }
}

class ExecSink extends DataFlow::Node {
  ExecSink() {
    exists(DataFlow::CallNode call |
      call.getTarget().hasQualifiedName("os/exec", "Command") or
      call.getTarget().hasQualifiedName("os/exec", "CommandContext") or
      call.getTarget().hasQualifiedName("os", "ReadFile") or
      call.getTarget().hasQualifiedName("os", "Open")
    |
      this = call.getArgument(0)
    )
  }
}

class DynamicPathConfig extends TaintTracking::Configuration {
  DynamicPathConfig() { this = "DynamicPathConfig" }

  override predicate isSource(DataFlow::Node source) { source instanceof ExternalStringSource }

  override predicate isSink(DataFlow::Node sink) { sink instanceof ExecSink }
}

from DynamicPathConfig cfg, DataFlow::PathNode source, DataFlow::PathNode sink
where cfg.hasFlowPath(source, sink)
select sink.getNode(), source, sink,
  "Externally influenced string may reach exec/file path.", source, sink
