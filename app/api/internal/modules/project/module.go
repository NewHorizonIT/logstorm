package project

import "go.uber.org/fx"

var Module = fx.Module("project",
	fx.Provide(
		NewProjectService,
		NewProjectHandler,
		NewLogCleanupWorker,
	),
	fx.Invoke(StartLogCleanupWorker),
)
