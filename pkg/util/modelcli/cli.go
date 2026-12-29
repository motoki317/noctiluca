package modelcli

type CLI struct {
	Command         []string // default of model.command
	Install, BinDir string   // BinDir is relative to the home directory
}
