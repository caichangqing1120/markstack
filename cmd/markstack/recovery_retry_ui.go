package main

func (state *model) retryBackupFromUI() {
	if err := state.retryDraftBackup(); err != nil {
		state.message = err.Error()
		return
	}
	state.message = state.local("已排队重试草稿备份", "Draft backup retry queued")
}
