package lower

var viewUnionContractHook viewContractHook

func init() { viewUnionContractHook = buildUnionReadContract }
