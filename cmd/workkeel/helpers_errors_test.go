package main

// Helpers of contract-errors.txtar.

func init() {
	// errors:tamper FILE changes the goal of a task record without updating
	// its hashes.
	register("errors:tamper", "tamper.mjs", func(h *hctx) error {
		file := h.arg(0)
		item, err := readObject(file)
		if err != nil {
			return err
		}
		contract := objectAt(item, "contract")
		if contract == nil {
			return errNotObject("contract")
		}
		contract.Set("goal", "Edited by hand")
		return writeText(file, formatJSON(item))
	})
	// errors:add-principal adds a Principal to the project policy, as a
	// policy update would.
	register("errors:add-principal", "add-principal.mjs", func(h *hctx) error {
		lock, err := readObject("workkeel.lock")
		if err != nil {
			return err
		}
		principals, ok := arrayAt(objectAt(lock, "policy"), "principals")
		if !ok {
			return errNotArray("policy.principals")
		}
		objectAt(lock, "policy").Set("principals", append(principals, "second-owner"))
		return writeText("workkeel.lock", formatJSON(lock))
	})
}
