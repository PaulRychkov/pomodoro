package main

import "go.uber.org/zap"

type memoryLoad struct {
	Percent       uint32
	FreeRAMMB     uint64
	TotalRAMMB    uint64
	FreeCommitMB  uint64
	TotalCommitMB uint64
}

func (m memoryLoad) fields() []zap.Field {
	return []zap.Field{
		zap.Uint32("memory_load_percent", m.Percent),
		zap.Uint64("ram_free_mb", m.FreeRAMMB),
		zap.Uint64("ram_total_mb", m.TotalRAMMB),
		zap.Uint64("commit_free_mb", m.FreeCommitMB),
		zap.Uint64("commit_total_mb", m.TotalCommitMB),
	}
}

func memoryFields() []zap.Field {
	load, ok := readMemoryLoad()
	if !ok {
		return nil
	}
	return load.fields()
}

func systemStalled(own bool, shell, shellKnown bool) bool {
	return !own && shellKnown && !shell
}
