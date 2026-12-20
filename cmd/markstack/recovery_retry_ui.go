package main

func (state *model) retryBackupFromUI() {
	if err := state.persistence.retryDraftBackup(state.session, &state.invalidator); err != nil {
		state.message = err.Error()
		return
	}
	state.message = state.local("已排队重试草稿备份", "Draft backup retry queued")
}
