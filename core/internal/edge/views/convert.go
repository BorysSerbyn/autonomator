package views

import "github.com/BorysSerbyn/autonomator/core/internal/engine"

func hookView(f engine.HookFacts) HookView {
	return HookView{
		Entry:         f.Entry,
		Remote:        f.Remote,
		RemoteState:   f.RemoteState,
		Called:        f.Called,
		Path:          f.Path,
		Description:   f.Description,
		Source:        f.Source,
		On:            f.On,
		When:          hookWhen(f),
		EachRunText:   eachRunText(f),
		RateText:      rateText(f.Rate),
		StalenessText: stalenessText(f.Staleness),
		WontRun:       wontRun(f.Dependencies),
		Batch:         f.Batch,
		Tools:         f.Tools,
		BuiltinTools:  f.BuiltinTools,
		Plugins:       f.Plugins,
		Model:         f.Model,
		Schedule:      f.Schedule,
		ScheduleText:  scheduleText(f.Schedule),
		Staleness:     f.Staleness,
		Timeout:       f.Timeout,
		Rate:          f.Rate,
		EachRun:       f.EachRun,
		CatchUpWindow: f.CatchUpWindow,
		GapList:       f.GapList,
		Effort:        f.Effort,
		Folder:        f.Folder,
		Session:       f.Session,
		AgentModel:    f.AgentModel,
		AgentEffort:   f.AgentEffort,
		Trusted:       f.Trusted,
		Untrusted:     Fix(f.Untrusted),
		Changes:       f.Changes,
		Resumed:       f.Resumed,
		Actions:       actions(f.Actions),
		Program:       programViewPtr(f.Program),
		CheckedTools:  f.CheckedTools,
		ToolsError:    f.ToolsError,
		Dependencies:  dependencyRows(f.Dependencies),
		Warnings:      f.Warnings,
	}
}

func dependencyRow(f engine.DependencyFacts) DependencyRow {
	return DependencyRow{
		Name:       f.Name,
		Called:     f.Called,
		Off:        f.Off,
		By:         SayAll(f.By),
		TrustedToo: f.TrustedToo,
		App:        appViewPtr(f.App),
		Permission: permissionViewPtr(f.Permission),
		SignIn:     signInViewPtr(f.SignIn),
		Stream:     streamViewPtr(f.Stream),
		Plugin:     pluginViewPtr(f.Plugin),
	}
}

func appView(f engine.AppFacts) AppView {
	return AppView{
		Name:          f.Name,
		Path:          f.Path,
		Description:   f.Description,
		Source:        f.Source,
		RunningScript: scriptPtr(f.RunningScript),
		Start:         scriptPtr(f.Start),
		Stop:          scriptPtr(f.Stop),
		Running:       f.Running,
		RunningText:   runningText(f),
		RunningError:  f.RunningError,
		Trusted:       f.Trusted,
		Untrusted:     Fix(f.Untrusted),
		Changes:       f.Changes,
		Problem:       Fix(f.Problem),
		Fix:           Fix(f.Fix),
		Dependents:    dependents(f.Dependents),
		HeldBy:        f.HeldBy,
		ReopenFailed:  Fix(f.ReopenFailed),
		ReopenFix:     Fix(f.ReopenFix),
	}
}

func permissionView(f engine.PermissionFacts) PermissionView {
	return PermissionView{
		Permission:  f.Permission,
		Label:       f.Label,
		State:       f.State,
		Where:       f.Where,
		SettingsURL: f.SettingsURL,
		Fix:         Fix(f.Fix),
		Blocks:      f.Blocks,
		Shown:       f.Shown,
		StateText:   permissionStateText(f.State),
		Dependents:  dependents(f.Dependents),
	}
}

func signInView(f engine.SignInFacts) SignInView {
	return SignInView{
		Name:       f.Name,
		Kind:       f.Kind,
		SignedIn:   f.SignedIn,
		Problem:    f.Problem,
		AccountOf:  f.AccountOf,
		Fix:        Fix(f.Fix),
		Actions:    actions(f.Actions),
		Dependents: dependents(f.Dependents),
	}
}

func streamView(f engine.StreamFacts) StreamView {
	return StreamView{
		Name:         f.Name,
		Remote:       f.Remote,
		RemoteState:  f.RemoteState,
		Path:         f.Path,
		Description:  f.Description,
		Source:       f.Source,
		Mode:         f.Mode,
		Interval:     f.Interval,
		Timeout:      f.Timeout,
		Program:      programViewPtr(f.Program),
		Enabled:      f.Enabled,
		Trusted:      f.Trusted,
		Untrusted:    Fix(f.Untrusted),
		Problem:      Fix(f.Problem),
		Fix:          Fix(f.Fix),
		Changes:      f.Changes,
		Dependents:   dependents(f.Dependents),
		LastPollAt:   f.LastPollAt,
		StartedAt:    f.StartedAt,
		LastEventAt:  f.LastEventAt,
		Error:        Say(f.Error),
		ErrorAt:      f.ErrorAt,
		Dependencies: dependencyRows(f.Dependencies),
		Held:         f.Held,
		Actions:      actions(f.Actions),
		Events:       streamEvents(f.Events),
		Hint:         streamHint(f.Undeclared),
		ModeText:     modeText(f),
		State:        f.State,
		Summary:      streamSummary(f),
		Health:       f.Health,
		WontRun:      wontRun(f.Dependencies),
	}
}

func streamEvent(f engine.StreamEventFacts) StreamEvent {
	return StreamEvent{
		Type:  f.Type,
		Label: f.Label,
		Hooks: f.Hooks,
	}
}

func pluginView(f engine.PluginFacts) PluginView {
	return PluginView{
		Name:         f.Name,
		Kind:         f.Kind,
		Endpoint:     f.Endpoint,
		Description:  f.Description,
		AccountOf:    f.AccountOf,
		Dependencies: dependencyRows(f.Dependencies),
		Dependents:   dependents(f.Dependents),
	}
}

func action(f engine.Action) Action {
	label := actionLabels[f.Name]
	if f.Name == "turn-on" && f.Review {
		label = reviewedTurnOnLabel
	}
	return Action{
		Name:    f.Name,
		Label:   label,
		Command: Command(f),
		Review:  f.Review,
	}
}

func setupStep(f engine.SetupStepFacts) SetupStep {
	return SetupStep{
		Step:     f.Step,
		Subject:  f.Subject,
		Section:  f.Section,
		Title:    f.Title,
		Done:     f.Done,
		Optional: f.Optional,
		Auto:     f.Auto,
		Prepare:  f.Prepare,
		SignIn:   f.SignIn,
		Setting:  f.Setting,
		Settings: f.Settings,
		Actions:  actions(f.Actions),
	}
}
