package engine

type Origin interface {
	Of(name *string)
}

func (v *LogsOutput) Qualify(o Origin) {
	o.Of(&v.Name)
	for i := range v.Runs {
		o.Of(&v.Runs[i])
	}
}

func (v *ClickOutput) Qualify(o Origin) {
	for _, s := range []*string{&v.Notification, &v.Hook, &v.Run, &v.Stream} {
		o.Of(s)
	}
}
