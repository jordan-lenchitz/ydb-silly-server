# api routes

## core routes
- `post /api/execute` for unsafe execution of arbitrary MUMPS code via xexe routine
- `get /api/global/:name` to reach into the global b*-trees directly
- `post /api/global/:name` to set values in the global b*-trees directly
- `delete /api/global/:name` to kill b*-tree subtrees directly
- `get /api/global/:name/tree` to walk the b*-tree with `$Q` via `^DATA`
- `get /api/vm/status` to inspect the ghost in the machine and view 'real' vm metadata
- `post /api/vm/provision` to spawn vm instances into `^ydbcloud`
- `get /api/vm/list` to enumerate all active vm nodes in `^ydbcloud`
- `delete /api/vm/:id` to purge vm state from `^ydbcloud`
- `get /api/files` to list the contents of the workspace sorted by suffix

## logs, intrinsics, cats, forge & tests
- `get /api/logs` to read structured telemetry from `^ydblogs` via `^LOG`
- `delete /api/logs` to clear `^ydblogs` entries by level
- `get /api/sys/intrinsics` to dump live `$ZV` `$ZCHSET` `$ZGBLDIR` `$ZRO` `$ZH` `$ZUT` `$ZPOS` `$ZL`
- `get /api/cats` to invoke the manual json compiler `$$C^ZDB()` on `^C`
- `post /api/cats` to seed new feline records into `^C` via `$$ADD^ZDB()`
- `post /api/forge` to dynamically forge and compile `ZEMOJI.m` via `ZR` `ZI` `ZS` and `$ZCHRAD`
- `get /api/decode/:char` to pass utf-8 bytes into the forged `$$^ZEMOJI` monolith
- `get /api/mumps/test` to execute the native MUMPS test suite `$$ALL^ZTEST()`
- `; eof`
