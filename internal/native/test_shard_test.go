package native

type testShard struct{ index, count int }

func (shard testShard) owns(piece int) bool { return piece%shard.count == shard.index }
