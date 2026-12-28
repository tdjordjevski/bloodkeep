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
