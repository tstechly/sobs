package main

// Service tag expressions, spec 10 §3.1. One expression per tag means the selector, the
// key:value `env:`/`version:` terms and the versions table can never disagree.

// svcTagEnvExpr is the env of a row: the semconv ≥1.27 key wins, then the deprecated one.
// mapCol is a fixed Go constant (ResourceAttributes, LogAttributes, Attributes), never input.
func svcTagEnvExpr(mapCol string) (string, []any) {
	return "if(mapContains(" + mapCol + ", ?), " + mapCol + "[?], " + mapCol + "[?])",
		[]any{"deployment.environment.name", "deployment.environment.name", "deployment.environment"}
}

func svcTagVersionExpr(mapCol string) (string, []any) {
	return mapCol + "[?]", []any{"service.version"}
}
