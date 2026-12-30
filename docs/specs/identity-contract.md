# Cross-system identity contract

Beacon, CoreLib and JianManager share the versioned `identityContract` object. The
first version uses `contractVersion: 1` and the following JSON field names.

```json
{
  "contractVersion": 1,
  "namespace": "prod",
  "serverId": "game-1",
  "role": "bukkit",
  "jmInstanceId": "jm-prod-game-1",
  "physical": { "bcCluster": "bc-a", "region": "area-a", "zone": "zone-a" },
  "corelib": { "serverId": "game-1", "zoneId": "zone-a" },
  "identityEpoch": 1,
  "observedAt": "2026-12-28T00:00:00Z"
}
```

`namespace`, `serverId`, `role`, `contractVersion`, `identityEpoch` and
`observedAt` are required in version 1. Beacon compares the namespace, server
identity and physical path against its persistent `server → zone → region →
bc_cluster` topology. Proxies are matched to their directly assigned cluster and the stored server kind. The registry rechecks the role and epoch when committing each observation, in the same critical section as its corresponding heartbeat, metrics, proxy links or declaration. A late registration with an older epoch cannot replace a newer registration.
`corelib.serverId` must agree with `serverId`, while
`corelib.zoneId` is a separate data partition key. Physical placement is checked using `physical.zone`. `jmInstanceId`
is carried for cross-system correlation and is not an authority for placement.

The agent register, heartbeat, report and declaration payloads accept the
optional `identityContract` field. A registration without the field records `identityStatus=legacy`. A later heartbeat, report or declaration without the field preserves the most recent identity status. A valid contract
records `verified`, epoch and version. A contract that drifts from Beacon's
identity is rejected with `IDENTITY_CONTRACT_MISMATCH` before the heartbeat or
runtime facts are written.

Beacon exposes the observation in both `/admin/v1/instances` and
`/admin/v2/servers` as `identityStatus`, `identityReason`,
`identityContractVersion` and `identityEpoch`. The status is an in-memory
observation associated with a runtime registration. `/admin/v2/servers` reports
`legacy` for an unregistered or old agent, while the persistent namespace/server
and placement tables remain the authority used for every validation.

The read-only topology snapshot also carries an optional `identityStatus` for
each online node. It omits the contract payload and identity metadata.
