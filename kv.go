package main

// Флаг KV — отметка оригинального пользователя Kittee Videos.
// В базовой схеме Kittee Plus колонки kv нет (она только для официального инстанса),
// поэтому наличие колонки определяется при старте, а запросы строятся динамически.
func (s *server) kvExpr(alias string) string {
	if s.kvSupported {
		return "COALESCE(" + alias + ".kv, false)"
	}
	return "false"
}
