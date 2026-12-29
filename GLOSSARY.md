# Bloodkeep

Bloodkeep runs a coding agent unattended against a git repo, one task at a time.

## Language

**Agent**:
The coding tool Bloodkeep starts to do the work, such as Claude Code.
_Avoid_: Familiar, bot, worker

**Run**:
One invocation of Bloodkeep, from start to finish, made up of one or more iterations.
_Avoid_: Job, session

**Iteration**:
One fresh start of the agent within a run, expected to complete a single task.
_Avoid_: Loop, pass, turn

**Task**:
The single piece of work an agent picks and completes in one iteration.
_Avoid_: Job, ticket

**Completion signal**:
The marker an agent outputs to say no tasks are left, which ends the run.
_Avoid_: Stop token, promise tag

**Placeholder**:
A named gap in the prompt, written `{{KEY}}`, that is filled with a value once, at the start of a run.
_Avoid_: Prompt argument, variable, template argument

**Command expression**:
A command written in the prompt as `` !`command` ``, whose output takes its place at the start of every iteration.
_Avoid_: Shell expression, shell block

**Worktree mode**:
A way to run in which the agent works in a separate Git worktree, so the user's checkout stays free.
_Avoid_: Isolation, sandbox

**Setup command**:
A command from the config that prepares the worktree once, before the first iteration.
_Avoid_: Install step, hook, bootstrap

**Temporary branch**:
The branch that worktree mode creates for one run, to be merged into the branch the run started on.
_Avoid_: Work branch, run branch
