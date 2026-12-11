package adaptation

// stockReport is what go/command/adamic_stock_js --json prints: each adapter it judged, by its directory's name, with
// every place its emitted JavaScript differs from before it, none when it means the same.
type stockReport struct {
	Adapters []struct {
		Name      string   `json:"name"`
		Different []string `json:"different"`
	} `json:"adapters"`
}
