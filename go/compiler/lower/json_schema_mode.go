package lower

type jsonSchemaMode uint8

func (mode jsonSchemaMode) functionName() string {
	if mode == jsonSchemaEncode {
		return "encodeJson"
	}
	return "decodeJson"
}
