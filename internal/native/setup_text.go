package native

// projectInstructions is the WORKKEEL.md text init writes. Workkeel 3 writes
// no launcher (WOR-12 9a-6b2, D8): the project runs the workkeel command at
// the version workkeel.lock pins.
const projectInstructions = `# Workkeel project instructions

Run the ` + "`" + `workkeel` + "`" + ` command at the version ` + "`" + `workkeel.lock` + "`" + ` pins; never hand-edit records under ` + "`" + `.ai-org/` + "`" + `.
Claim before work and stay inside the task's approved paths, tools, network and data.
Match and read applicable Skills; report what was applied, checked and left unverified.
Hand off the exact committed candidate with evidence; ` + "`" + `task evidence-check` + "`" + ` helps map criteria.
A different registered Agent reviews it; an approving Principal closes it. Closing never publishes.
Commit ` + "`" + `workkeel.lock` + "`" + ` and this file now; commit ` + "`" + `.ai-org/` + "`" + ` after task records are created.
Ignore ` + "`" + `.workkeel/` + "`" + ` (local settings). Make a baseline Git commit before starting task work.
Details: https://github.com/zsz1210/workkeel/blob/main/docs/getting-started/workkeel.md
`
