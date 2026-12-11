package main

// verdictRecord is one adapter's verdict as --json prints it: its name, how many of its files were compared, the files
// it changes that emit none of tsc's JavaScript, and every place its JavaScript differs, empty when it is identical.
type verdictRecord struct {
	Name      string   `json:"name"`
	Compared  int      `json:"compared"`
	Unread    []string `json:"unread"`
	Different []string `json:"different"`
}
