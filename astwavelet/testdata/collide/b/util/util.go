package util

func Helper() { helper() }

func helper() {}

type Config struct{}

func (Config) Validate() error { return nil }
