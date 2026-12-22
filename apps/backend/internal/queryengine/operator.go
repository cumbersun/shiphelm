package queryengine

type Operator interface {
	Build(expr string, value any) (string, []any, error)
}
