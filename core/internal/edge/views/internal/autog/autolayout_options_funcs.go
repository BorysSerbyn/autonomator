package autog

func WithLayerSpacing(spacing float64) Option {
	return func(o *options) {
		o.params.LayerSpacing = spacing
	}
}

func WithNodeSpacing(spacing float64) Option {
	return func(o *options) {
		o.params.NodeSpacing = spacing
	}
}

// WithNodeFixedSize sets the same size to all nodes in the source graph.
func WithNodeFixedSize(w, h float64) Option {
	return func(o *options) {
		o.params.NodeFixedW = w
		o.params.NodeFixedH = h
	}
}
