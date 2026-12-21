package graphviz

type GraphOption func(g *Graphviz)

func WithName(name string) GraphOption {
	return func(g *Graphviz) {
		g.name = name
	}
}

// WithDirectedType sets the kind of the graph that Graph makes. With a nil
// kind, Graph returns ErrNotAnObject.
func WithDirectedType(desc *GraphDescriptor) GraphOption {
	return func(g *Graphviz) {
		g.dir = desc
	}
}
