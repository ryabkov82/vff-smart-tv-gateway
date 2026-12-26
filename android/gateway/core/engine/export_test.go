package engine

func SetStartHoldForTest(ch <-chan struct{}) {
	startHold = ch
}

func SetStateForTest(e *Engine, state string) {
	e.mu.Lock()
	e.state = state
	e.mu.Unlock()
}
