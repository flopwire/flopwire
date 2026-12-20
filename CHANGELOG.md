# Changelog

## [0.7.0](https://github.com/flopwire/flopwire/compare/v0.6.5...v0.7.0) (2026-12-20)


### Features

* **agent:** default new connected installations to minimal storage ([#278](https://github.com/flopwire/flopwire/issues/278)) ([04f9831](https://github.com/flopwire/flopwire/commit/04f983106649233df026d85df234ffa14ba3007b))
* **agent:** explicitly assign legacy upload queue ownership ([#283](https://github.com/flopwire/flopwire/issues/283)) ([54712c7](https://github.com/flopwire/flopwire/commit/54712c7f8f4069800de95646c60e483d211100f3))
* **agent:** expose local work and CPU diagnostics ([#299](https://github.com/flopwire/flopwire/issues/299)) ([8b30be3](https://github.com/flopwire/flopwire/commit/8b30be359b40fbe4de93aa512cf78f16ea1585d9))
* **agent:** name the credential source in setup --check and agent status ([c3beb2d](https://github.com/flopwire/flopwire/commit/c3beb2d327c94c90d4f9e0cc6e555dadaded7483)), refs [#71](https://github.com/flopwire/flopwire/issues/71)
* **agent:** preserve sync provenance and committed export delivery ([dd804a5](https://github.com/flopwire/flopwire/commit/dd804a59a1efd01ef8c353fa54853aed71a7ac2d))
* automate verified off-site backups with restic ([#453](https://github.com/flopwire/flopwire/issues/453)) ([fc821b3](https://github.com/flopwire/flopwire/commit/fc821b38a757f06c5d9f5fced61ad3d68556e1e8))
* **change:** find sessions from captured commit evidence ([#256](https://github.com/flopwire/flopwire/issues/256)) ([1b29932](https://github.com/flopwire/flopwire/commit/1b299329471b68d8c63a07d057da8e0a99693d68))
* **cli:** name commit evidence lookup trace ([#333](https://github.com/flopwire/flopwire/issues/333)) ([898e3f6](https://github.com/flopwire/flopwire/commit/898e3f6d080ca5feb5bd5b28f5f2a77c369b5f3b))
* compact MCP coverage with full detail access ([#329](https://github.com/flopwire/flopwire/issues/329)) ([bf8903c](https://github.com/flopwire/flopwire/commit/bf8903c5f30adcbd9fc000ec8042d5a0e6aa1e77))
* **console:** match the admin console to the homepage design ([#345](https://github.com/flopwire/flopwire/issues/345)) ([9ddc138](https://github.com/flopwire/flopwire/commit/9ddc138052c3194c26ad29aa105855b9a6be3e9b))
* default enrolled retrieval to the shared server ([d069360](https://github.com/flopwire/flopwire/commit/d0693600f6b90793dfa526a6095d119ea2630ed8))
* **devicesync:** require durable proofs for protected source capture ([#185](https://github.com/flopwire/flopwire/issues/185)) ([f29f935](https://github.com/flopwire/flopwire/commit/f29f935375adf7c4728aecbf2859d59feb680f82))
* **hook:** add bounded private delivery diagnostics ([#312](https://github.com/flopwire/flopwire/issues/312)) ([c89f915](https://github.com/flopwire/flopwire/commit/c89f9158b3e2376d8af4bb928c35ccdabaa8c565))
* **import:** recover CASS-only history with explicit provenance ([70ec399](https://github.com/flopwire/flopwire/commit/70ec39991c3aa3d16fc8e12466e5471bb523d228))
* **install:** curl installer at flopwire.com/install.sh ([#387](https://github.com/flopwire/flopwire/issues/387)) ([bb92921](https://github.com/flopwire/flopwire/commit/bb92921d43555c6744835d03d0f711a3a4f0cb36))
* **landing:** publish messaging and shared history homepage ([#326](https://github.com/flopwire/flopwire/issues/326)) ([44e8283](https://github.com/flopwire/flopwire/commit/44e828341999da2bbe3593183b4727f23c27efdd))
* **mcp:** add contextual next actions to tool results ([#328](https://github.com/flopwire/flopwire/issues/328)) ([17c10b1](https://github.com/flopwire/flopwire/commit/17c10b17a0ec6f8fe5d7d4c1ba972c271f1d5ddc))
* **messaging:** add explicit retries for ended recipient sessions ([#319](https://github.com/flopwire/flopwire/issues/319)) ([36184a4](https://github.com/flopwire/flopwire/commit/36184a4a3e010f1fb1dd3abda9de51e74708e164))
* **plugins:** hooks find flopwire through a shim and a recorded binary path ([e4ea25e](https://github.com/flopwire/flopwire/commit/e4ea25effccc27a01d7e71aa346e9b7697272a2c))
* **plugins:** hooks find flopwire through a shim and a recorded path ([6a72fae](https://github.com/flopwire/flopwire/commit/6a72faeab4366e81bd2f4309c2d86f27359a3567))
* **probe:** --as-installed runs the plugins' own hook commands ([e87add2](https://github.com/flopwire/flopwire/commit/e87add2d853cac205ceba660e471c536efcd1a7b))
* read recent repository coordination threads ([90734a7](https://github.com/flopwire/flopwire/commit/90734a74aebc5e3ca44d165a5c340b4bad42de9b))
* **release:** publish binaries and the server image on each tag ([#342](https://github.com/flopwire/flopwire/issues/342)) ([2a126c1](https://github.com/flopwire/flopwire/commit/2a126c1aa468d99f704ad5ba8372b01556511593))
* require explicit intent for native session wakes ([#441](https://github.com/flopwire/flopwire/issues/441)) ([924014c](https://github.com/flopwire/flopwire/commit/924014c8e89fa5c3a40640a5757adfc1fff479ed))
* **search:** add opt-in bounded hosted grep continuations ([#276](https://github.com/flopwire/flopwire/issues/276)) ([7a9d7a0](https://github.com/flopwire/flopwire/commit/7a9d7a0eadcffa2f8533480caa6aa9ad50fc401b))
* support Google Antigravity CLI sessions ([#468](https://github.com/flopwire/flopwire/issues/468)) ([fa73401](https://github.com/flopwire/flopwire/commit/fa7340129efedca517325af06bd2ddf076e5485d))
* **sync:** add authenticated policy metadata client ([1f7581d](https://github.com/flopwire/flopwire/commit/1f7581d7fb4e8605005afee7f160014d4daff0cf))
* **sync:** allow compact restriction requests for scope limits ([#184](https://github.com/flopwire/flopwire/issues/184)) ([c930b9e](https://github.com/flopwire/flopwire/commit/c930b9e8a835b5d4c1367a674af01c5b7f92f558))
* **sync:** bind metadata policy requests to reported device directories ([38c8216](https://github.com/flopwire/flopwire/commit/38c82161c26c6994d1819ea339ca4c97d330d340))
* **sync:** define acknowledged host policy wire contract ([e55729d](https://github.com/flopwire/flopwire/commit/e55729d9ea06dce936eec4877cd74166292008bd))
* **sync:** define acknowledged host policy wire contract ([9715b33](https://github.com/flopwire/flopwire/commit/9715b3350bbbc8db5bdba40ebd26a510c27219a8))
* **sync:** identify recovered copies for restriction-only reconciliation ([#183](https://github.com/flopwire/flopwire/issues/183)) ([71af81b](https://github.com/flopwire/flopwire/commit/71af81b47994bd25132f5a69323823522da94cd3))
* **upgrade:** flopwire upgrade, and a notice when a newer release exists ([#394](https://github.com/flopwire/flopwire/issues/394)) ([44b173f](https://github.com/flopwire/flopwire/commit/44b173fce547ba87b589a204a30744b5029d203e))
* wake idle Antigravity conversations in tmux ([#478](https://github.com/flopwire/flopwire/issues/478)) ([f87b458](https://github.com/flopwire/flopwire/commit/f87b458df0967d2924d8d5516e71b6646b6fcac9))


### Bug Fixes

* **agent:** avoid repeated Cowork enforcement while retaining failed purges ([c60d75a](https://github.com/flopwire/flopwire/commit/c60d75abc8527f9df07852a6bf24048479467494))
* **agent:** avoid unrelated desktop discovery during capture authorization ([#463](https://github.com/flopwire/flopwire/issues/463)) ([63d8f48](https://github.com/flopwire/flopwire/commit/63d8f48e19c6b46d351bc8294d915b6c8a9cedf1))
* **agent:** bind cached collection policy to authority and pause unknown collection ([#275](https://github.com/flopwire/flopwire/issues/275)) ([18e3c04](https://github.com/flopwire/flopwire/commit/18e3c04c2b31c442cc88799990b957e4068b4143))
* **agent:** bound Cowork passes without expiring local preparation ([7a18947](https://github.com/flopwire/flopwire/commit/7a18947b231938fbf9582917f12cb8820ef584e2))
* **agent:** connect to the server after a first login without a restart ([f27d685](https://github.com/flopwire/flopwire/commit/f27d68552e60fa903485015edd19e87f78cd2bfa)), refs [#71](https://github.com/flopwire/flopwire/issues/71)
* **agent:** credential source visibility; bus starts on first login ([5f21ed8](https://github.com/flopwire/flopwire/commit/5f21ed8f060bab31a2e63cba0728eaf9d62446cc))
* **agent:** decouple Antigravity catalog locking and refresh on WAL churn ([#495](https://github.com/flopwire/flopwire/issues/495)) ([4c1bc8d](https://github.com/flopwire/flopwire/commit/4c1bc8d1a81400544b11d5f421d80a6513dd3d8d))
* **agent:** keep companion ownership across indexing order ([#395](https://github.com/flopwire/flopwire/issues/395)) ([8503a90](https://github.com/flopwire/flopwire/commit/8503a90be6b5473940278d78a671ef102015b430))
* **agent:** keep status responsive during capture and diagnostic waits ([b41fd10](https://github.com/flopwire/flopwire/commit/b41fd10fabd815c8d44a86a97f40d8896823432b))
* **agent:** preserve delegated once execution contract ([#273](https://github.com/flopwire/flopwire/issues/273)) ([0051939](https://github.com/flopwire/flopwire/commit/0051939a36eed2a7d186c6d2f446fc343b71bd7a))
* **agent:** prevent persisted upload queues crossing authorities ([#282](https://github.com/flopwire/flopwire/issues/282)) ([c66aa9a](https://github.com/flopwire/flopwire/commit/c66aa9a346526228f65335ce61f0103555d6368c))
* **agent:** refresh the Antigravity catalog before upload admission ([#481](https://github.com/flopwire/flopwire/issues/481)) ([f2b4dc3](https://github.com/flopwire/flopwire/commit/f2b4dc37a3962df4c2eb4b55b19f1a501449137a))
* **agent:** remove the prepare-legacy-tails and assign-legacy-queue commands ([#379](https://github.com/flopwire/flopwire/issues/379)) ([01eb7fc](https://github.com/flopwire/flopwire/commit/01eb7fc432b60346536a4f8c5b6cd44f8155f285))
* **agent:** say when this shell's credential is not the running agent's ([9a767aa](https://github.com/flopwire/flopwire/commit/9a767aaad3600143b0df3d4bf5c67152a2b79632))
* **agent:** settle deleted worktrees before one-shot completion ([#280](https://github.com/flopwire/flopwire/issues/280)) ([21ca078](https://github.com/flopwire/flopwire/commit/21ca07869eff0bb13a886b7ac79add4a4c67f7dc))
* **agent:** start Cowork RPC timeout after local preparation ([8d4b970](https://github.com/flopwire/flopwire/commit/8d4b970f081d9b7774660aedfe1f7d8be0c14682))
* **agent:** status no longer queues on the index writer; setup --check uses ping ([8bf752e](https://github.com/flopwire/flopwire/commit/8bf752ecf878be7161dd0f8342c5deb8558d82b9))
* **agent:** stop a status scan when its client hangs up ([203dbca](https://github.com/flopwire/flopwire/commit/203dbca547054736d8471ddb8f5556c6a88ca550))
* **agent:** yield before locking the recovery scope ([#423](https://github.com/flopwire/flopwire/issues/423)) ([fe1d5d9](https://github.com/flopwire/flopwire/commit/fe1d5d9cda16e4ad6f2873dd6b83d1d9adfd769d))
* **antigravity:** support task-tray wake, Stop idle, and wake outcome reporting ([#501](https://github.com/flopwire/flopwire/issues/501)) ([be9ccb5](https://github.com/flopwire/flopwire/commit/be9ccb527c3d0ebe2a4317719ff83a078ce3911b))
* avoid duplicate OpenCode messaging instructions ([#323](https://github.com/flopwire/flopwire/issues/323)) ([e2f707a](https://github.com/flopwire/flopwire/commit/e2f707a1d750c91a171494bfb4662f501797c648))
* **bench:** bound stderr drain after idle child exits ([642dae8](https://github.com/flopwire/flopwire/commit/642dae8500b43d077a65b95256e9326b05bd09e3))
* **bench:** fail on unexpected idle agent exits ([eced3cc](https://github.com/flopwire/flopwire/commit/eced3ccca0b4e5ccb452713a557f4d3bdfe1caa4))
* **bench:** isolate vendor credentials and classify compatibility smoke ([5f7ba25](https://github.com/flopwire/flopwire/commit/5f7ba257fc5ad457c56b99ce56d9e5116c742a5e))
* **bench:** isolate vendor credentials and classify compatibility smoke ([91068e3](https://github.com/flopwire/flopwire/commit/91068e3ad4cbfd5e9b47d38c8d07685bd482c1b8))
* **bench:** reject unexpected idle agent exits ([86e9261](https://github.com/flopwire/flopwire/commit/86e92619257a3ee5070b15d2d91633c029eb6a1e))
* **bench:** run the pinned baseline without unsupported flags ([05ffbbe](https://github.com/flopwire/flopwire/commit/05ffbbe4e0860d004fe8e2d004418ec762654cf0))
* **bench:** support the historical baseline without opencode flags ([37bd482](https://github.com/flopwire/flopwire/commit/37bd48201c6c02cd033666467313d4e082a36c61))
* **bench:** synchronize live stderr snapshots ([f600d97](https://github.com/flopwire/flopwire/commit/f600d97108f5fda855f94fa8fc5cc9d6e1127fe0))
* **bench:** synchronize live stderr snapshots ([b08eaaf](https://github.com/flopwire/flopwire/commit/b08eaaf22486784a9da546fb9d4d62fb90e8d8c5))
* bound ingest batches by retained text bytes ([e4f482e](https://github.com/flopwire/flopwire/commit/e4f482e8f467e14e7fef3cab61ebcc9ef7287a1d))
* bound repository labels to returned session sources ([8e2d6ca](https://github.com/flopwire/flopwire/commit/8e2d6ca5bdbd6668964e9f38024803f549b88426))
* bound repository labels to returned session sources ([cb93b45](https://github.com/flopwire/flopwire/commit/cb93b45d72ee567178d1d6717e1d958db0c3de5a))
* bound repository labels to returned session sources ([a945f68](https://github.com/flopwire/flopwire/commit/a945f68c6a0bb1a5429d5bda5a1b2a7d85394127))
* bound repository labels to returned session sources ([781cea2](https://github.com/flopwire/flopwire/commit/781cea22e62e171500e7f0b73bd9782acb0bb188))
* **bus:** preserve idle presence and deliver durable failure notices ([42b2833](https://github.com/flopwire/flopwire/commit/42b2833b528b7a6da100895f173e4243b5aa11ac))
* **bus:** recover status leases after clock rollback ([73968ec](https://github.com/flopwire/flopwire/commit/73968ec0adfc5e85191ef86b2d187985227636f1))
* **bus:** retain confirmed idle sessions and report failed deliveries ([6088c16](https://github.com/flopwire/flopwire/commit/6088c16234d57fadddd233a32fa1dd1316b95143))
* **bus:** rotate unprinted delivery notices fairly ([a77cfc1](https://github.com/flopwire/flopwire/commit/a77cfc1556c00df90897508b69161e019ead3084))
* **change:** accept expanded repository scopes ([#286](https://github.com/flopwire/flopwire/issues/286)) ([40fe260](https://github.com/flopwire/flopwire/commit/40fe2601729152978183c8140d3582c4cfa2cb7c))
* **change:** drain commit evidence without lookup requests ([#260](https://github.com/flopwire/flopwire/issues/260)) ([fa6bd30](https://github.com/flopwire/flopwire/commit/fa6bd309f356d3c6b2835c08267a19094dd117b0))
* **change:** preserve unique evidence during local upgrade ([#258](https://github.com/flopwire/flopwire/issues/258)) ([2c1959e](https://github.com/flopwire/flopwire/commit/2c1959eeb593da526516b35b65ae8cfa02193631))
* clarify history and coordination in agent discovery copy ([#405](https://github.com/flopwire/flopwire/issues/405)) ([deb2bac](https://github.com/flopwire/flopwire/commit/deb2bacdbdb3c8acc22c62838922fa865c407fe2))
* **cli:** exit successfully for top-level help ([#290](https://github.com/flopwire/flopwire/issues/290)) ([1ff3a82](https://github.com/flopwire/flopwire/commit/1ff3a82051a2bfadf082e5b888cf8238d840954b))
* **cli:** only setup replaces a recorded binary that still exists ([bdfbb26](https://github.com/flopwire/flopwire/commit/bdfbb26afe91b9886a1c4e021887598558ca3e63))
* **codex:** forward the custom daemon socket to MCP ([#382](https://github.com/flopwire/flopwire/issues/382)) ([1d1617a](https://github.com/flopwire/flopwire/commit/1d1617aa32758f448cb004da277fddf9582443f9))
* complete messaging polls after presence changes ([#459](https://github.com/flopwire/flopwire/issues/459)) ([7cb5076](https://github.com/flopwire/flopwire/commit/7cb50763cd4f22f7ec86529ac8be623542cdeb23))
* **console:** align login copy with the homepage; raise input edge contrast ([#376](https://github.com/flopwire/flopwire/issues/376)) ([5aa8af0](https://github.com/flopwire/flopwire/commit/5aa8af00aa46e97aea82e1e4e9ee8c407ca47bea))
* correct messaging recovery feedback ([#324](https://github.com/flopwire/flopwire/issues/324)) ([8a725a5](https://github.com/flopwire/flopwire/commit/8a725a5f2ca13a87c4309a0437c61baf0f105567))
* **deploy:** restart database and object storage after host reboot ([792980d](https://github.com/flopwire/flopwire/commit/792980d1e1cbf71ff49ffc695ec50982fd817025))
* **devicesync:** cancel optional status redaction queries ([0a89604](https://github.com/flopwire/flopwire/commit/0a8960492567d756e6cd50d5066048dc8112a661))
* **devicesync:** own serial spool reference transitions ([4ab97c7](https://github.com/flopwire/flopwire/commit/4ab97c72230441fef0cbe1fa4cf0dc62ae0a2f89))
* **devicesync:** qualify empty native generations before capture ([#191](https://github.com/flopwire/flopwire/issues/191)) ([99a5673](https://github.com/flopwire/flopwire/commit/99a5673b7427ff64b1781cc5e7975332b3dd1ed4))
* **devicesync:** remove the legacy canonical tail layout ([#402](https://github.com/flopwire/flopwire/issues/402)) ([33c2341](https://github.com/flopwire/flopwire/commit/33c2341b814041509471e81acea7ff8581451a54))
* **devicesync:** require matching collector origin for capture evidence ([#189](https://github.com/flopwire/flopwire/issues/189)) ([60be06c](https://github.com/flopwire/flopwire/commit/60be06c44bcd2060bfd06474dcdda8bfd30e7ed8))
* **devicesync:** retain committed tails through capture publication ([#217](https://github.com/flopwire/flopwire/issues/217)) ([86cd812](https://github.com/flopwire/flopwire/commit/86cd8127896f2ee647b48752997f7602323966af))
* **devicesync:** use an export append only on a line boundary ([2fa6a25](https://github.com/flopwire/flopwire/commit/2fa6a25cc56cb6b21c618197afbf875fb768bd61))
* **devin:** bound the store poller's work to what changed ([91455d6](https://github.com/flopwire/flopwire/commit/91455d68ec24c4a0d8806ea31618303505aa3225))
* **devin:** keep live session graphs across polls ([186ba05](https://github.com/flopwire/flopwire/commit/186ba058aa6165fb8aca3c3155fed2665ef74ead))
* **devin:** read a main chain switch by row id ([e78c427](https://github.com/flopwire/flopwire/commit/e78c42753240aa1694b5c6f6ebc0998b419fe0bf))
* distinguish repository identity from worktree labels ([b3f0049](https://github.com/flopwire/flopwire/commit/b3f00490b2a74dea2d225306e41fa9c60513be20))
* distinguish setup inspection from session readiness ([#315](https://github.com/flopwire/flopwire/issues/315)) ([01e6449](https://github.com/flopwire/flopwire/commit/01e64491c636dd485de9b8907d720a70b188ba04))
* **e2e:** measure initial corpus sync from fixed snapshots ([#426](https://github.com/flopwire/flopwire/issues/426)) ([14101bc](https://github.com/flopwire/flopwire/commit/14101bc8e5b24d544d066780a995c967fd72c1a4))
* **e2e:** use the pinned MinIO image from compose.yaml ([#416](https://github.com/flopwire/flopwire/issues/416)) ([9e4f579](https://github.com/flopwire/flopwire/commit/9e4f5797c78eb3b0087e4bd2f5da771cffc1203e))
* exit flopwire mcp on SIGTERM while stdin stays open ([#483](https://github.com/flopwire/flopwire/issues/483)) ([42d49cb](https://github.com/flopwire/flopwire/commit/42d49cb9fe690ec386541c31472bea89f4d114f3))
* follow device credential rotations in MCP retrieval ([f74ee40](https://github.com/flopwire/flopwire/commit/f74ee40cee4c9559e1491024ea030e3b8dd56e11))
* **grep:** avoid suggesting timeouts above the maximum ([#373](https://github.com/flopwire/flopwire/issues/373)) ([40e4010](https://github.com/flopwire/flopwire/commit/40e4010fdfcdfee1b7eaaa1770c3fe1b25ce646a))
* **grep:** bound literal expansion work for long patterns ([30a7625](https://github.com/flopwire/flopwire/commit/30a76254836933568afb6909e9a9c758ebf87904))
* **grep:** execute unindexed queries within explicit sessions ([#266](https://github.com/flopwire/flopwire/issues/266)) ([883a467](https://github.com/flopwire/flopwire/commit/883a467f427be88f05a58c2751a08f1cb30e6d86))
* **grep:** mark unproductive MCP timeouts as errors ([#265](https://github.com/flopwire/flopwire/issues/265)) ([007c29a](https://github.com/flopwire/flopwire/commit/007c29a9fa19adfb7e8ddba465e5738adeb6bc9f))
* **grep:** narrow literal regex alternatives with whole substrings ([50cc3b6](https://github.com/flopwire/flopwire/commit/50cc3b6030c042163e0534521f4d0ca994d0f8c6))
* **grep:** stream large filtered cohorts for finite alternatives ([#349](https://github.com/flopwire/flopwire/issues/349)) ([574d45c](https://github.com/flopwire/flopwire/commit/574d45c83614d952198b1816a74d7f7d4227a148))
* **grep:** use full literal regex alternatives for candidates ([5f51345](https://github.com/flopwire/flopwire/commit/5f513459cd242b8829a16d5066c891f1373766f0))
* guide commit lookup through captured evidence ([#263](https://github.com/flopwire/flopwire/issues/263)) ([9761395](https://github.com/flopwire/flopwire/commit/976139598af5c541ceba5b1a2d67dbf6cabbaf45))
* guide interpretation of missing history coverage ([#318](https://github.com/flopwire/flopwire/issues/318)) ([653319c](https://github.com/flopwire/flopwire/commit/653319c4a422b9b767058ced29e0f3dcb1ba78cc))
* **http:** preserve responses after maximum retrieval budget ([#348](https://github.com/flopwire/flopwire/issues/348)) ([5f1d031](https://github.com/flopwire/flopwire/commit/5f1d031f54e4933f6171deca02207697d90b9424))
* identify grep startup timeouts and avoid session sorting ([d907263](https://github.com/flopwire/flopwire/commit/d907263e2d1fce9f1dc7c46c5109002bd0a54472))
* **ingest:** advance conversation activity from message timestamps ([09c2bc4](https://github.com/flopwire/flopwire/commit/09c2bc433db85ab0a98682c70613cd1a7d1cc3b2))
* **ingest:** anchor Cowork historical source traversal ([#322](https://github.com/flopwire/flopwire/issues/322)) ([3191834](https://github.com/flopwire/flopwire/commit/319183469f1996e97cb6f657b7b8ef9dc06c6dfe))
* **ingest:** bound stored policy sweep pages ([#192](https://github.com/flopwire/flopwire/issues/192)) ([2b4fcfd](https://github.com/flopwire/flopwire/commit/2b4fcfd9e1f2e0674f4d21971bcf038071cc9c1f))
* **ingest:** keep session activity current with message timestamps ([6f80dd1](https://github.com/flopwire/flopwire/commit/6f80dd18e4e5071d963484b8f54e95e9cc69ff7c))
* **ingest:** preserve literal NUL escapes in enrichment JSON ([c7d1727](https://github.com/flopwire/flopwire/commit/c7d1727cf23861f26628160079b591e1b6a5787c))
* **ingest:** reserve exact device paths during flush ([65a0518](https://github.com/flopwire/flopwire/commit/65a051813554ff1a4ebbf06d286cca0b2caec446))
* keep required terms during lexical search fallback ([61957b7](https://github.com/flopwire/flopwire/commit/61957b7828d3d53868c12d90d48029d259bf58c2))
* **landing:** add favicon compatibility assets ([#396](https://github.com/flopwire/flopwire/issues/396)) ([771aa56](https://github.com/flopwire/flopwire/commit/771aa561b1c5eb191a9faaa40e220e7d95852123))
* **localindex:** read the extraction summary from one snapshot ([923208b](https://github.com/flopwire/flopwire/commit/923208b42b9dcea9952b406fc3d342d77dedd4af))
* **localindex:** read the extraction summary on the read pool, not the writer ([0ede2d0](https://github.com/flopwire/flopwire/commit/0ede2d088d41d270259fb22bc71ae0bd04fc95e1))
* **localindex:** refresh commit evidence for every tool input ([#335](https://github.com/flopwire/flopwire/issues/335)) ([18e8255](https://github.com/flopwire/flopwire/commit/18e825513b865542b2fdab2cd527adaea659cd83))
* **localindex:** run one extraction summary scan at a time ([b40e04c](https://github.com/flopwire/flopwire/commit/b40e04cd3f7fea37d6ed67963876257117675890))
* make incomplete CLI searches detectable ([791981e](https://github.com/flopwire/flopwire/commit/791981e71aa8324168e5a3405c91bbb45b787583))
* make parse backlog admission threshold configurable ([#455](https://github.com/flopwire/flopwire/issues/455)) ([0accb3c](https://github.com/flopwire/flopwire/commit/0accb3cc7b98a1f5005ef1d723056a8f47e5431d))
* **mcp:** clarify agent tool purposes and discovery wording ([#408](https://github.com/flopwire/flopwire/issues/408)) ([8cd6e44](https://github.com/flopwire/flopwire/commit/8cd6e44e3655946410be256962ee3a36f73eaeee))
* **mcp:** diagnose live processes using replaced executables ([#246](https://github.com/flopwire/flopwire/issues/246)) ([e44ef26](https://github.com/flopwire/flopwire/commit/e44ef265289854506ce762b86cc063fffa401930))
* **mcp:** resolve repositories from the calling session ([#247](https://github.com/flopwire/flopwire/issues/247)) ([3350127](https://github.com/flopwire/flopwire/commit/33501273c320600cbcb2549387a4319ee7855c41))
* **messaging:** explain acceptance and ended session recovery ([#317](https://github.com/flopwire/flopwire/issues/317)) ([1f7988f](https://github.com/flopwire/flopwire/commit/1f7988feb317cd4783ae8c8f15ac41799de61ec2))
* **messaging:** honor stopped Claude parent turns ([#244](https://github.com/flopwire/flopwire/issues/244)) ([30092eb](https://github.com/flopwire/flopwire/commit/30092ebc8e91ac32a6b7571c47322365d5e69576))
* **messaging:** isolate retained inboxes by server and device ([#274](https://github.com/flopwire/flopwire/issues/274)) ([9685b4d](https://github.com/flopwire/flopwire/commit/9685b4d2b5e4a50879036dc7d9eb017108101139))
* **messaging:** resolve shared reference excerpts with receiver authority ([#267](https://github.com/flopwire/flopwire/issues/267)) ([b4f4bb5](https://github.com/flopwire/flopwire/commit/b4f4bb5ec1cf9523db827f5775273239aa140b7b))
* **plugins:** a newer flopwire on PATH beats a stale recorded path ([113bb43](https://github.com/flopwire/flopwire/commit/113bb4383fe0e16de5f4951f50cf08829bd262ee))
* **plugins:** the MCP server finds flopwire through the shim too ([efd7fcf](https://github.com/flopwire/flopwire/commit/efd7fcfe65aaf5d32eb6201b5db7bb2c753332b3))
* poll overflowing hot transcripts fairly ([#457](https://github.com/flopwire/flopwire/issues/457)) ([ee2e0b2](https://github.com/flopwire/flopwire/commit/ee2e0b29d35f2232e02d4872cc6f6344a664f868))
* **presence:** bound uncertain holders and normalize idle clocks ([31a0aef](https://github.com/flopwire/flopwire/commit/31a0aef3140b93ddc133b551eb3e266a9f7138d2))
* preserve Antigravity subagent lineage in the shared index ([#471](https://github.com/flopwire/flopwire/issues/471)) ([14995fb](https://github.com/flopwire/flopwire/commit/14995fb4dcb3603b8c3c2d4cd3f133fdffa3dd8a))
* preserve explicit source in read continuations ([84abec6](https://github.com/flopwire/flopwire/commit/84abec6cf6d3c17142139979985a6554be820061))
* preserve JSON structure when masking assignments ([#473](https://github.com/flopwire/flopwire/issues/473)) ([a9c811f](https://github.com/flopwire/flopwire/commit/a9c811fb7aaf4c421ebb923088c0946b2205757c))
* preserve retained repository scope without a full index ([#272](https://github.com/flopwire/flopwire/issues/272)) ([a060f20](https://github.com/flopwire/flopwire/commit/a060f20258d3496c6f6a051a7d426884b2eb4ed1))
* preserve server disk headroom during backup staging ([#454](https://github.com/flopwire/flopwire/issues/454)) ([09a65cc](https://github.com/flopwire/flopwire/commit/09a65cccacda1365e37dd763e8dadf3c04020d54))
* **probe:** forward hook output before confirmation ([#310](https://github.com/flopwire/flopwire/issues/310)) ([eb58bb4](https://github.com/flopwire/flopwire/commit/eb58bb48f2ebbfeb3dc791ff1e4725cf77f2d9d5))
* **probe:** match Codex token refresh precedence ([#289](https://github.com/flopwire/flopwire/issues/289)) ([666b02e](https://github.com/flopwire/flopwire/commit/666b02e6435e4dc01cb93a70b5d4ec09ab6f43f6))
* **raw:** refuse unverified local evidence substitutions ([#281](https://github.com/flopwire/flopwire/issues/281)) ([2008554](https://github.com/flopwire/flopwire/commit/2008554989332441158e74a60067732097886722))
* **read:** preserve cited lines within focus budgets ([#284](https://github.com/flopwire/flopwire/issues/284)) ([3fc0415](https://github.com/flopwire/flopwire/commit/3fc041537e2cc18f0ace9ba6661b3ffe80ca93bb))
* refresh Antigravity workspace placement for messaging ([#470](https://github.com/flopwire/flopwire/issues/470)) ([7f8e8c6](https://github.com/flopwire/flopwire/commit/7f8e8c68fd93a3259c0e7203c00bd07d1200428d))
* refresh unresolved Antigravity reply recipients and references ([#474](https://github.com/flopwire/flopwire/issues/474)) ([69bf640](https://github.com/flopwire/flopwire/commit/69bf640058ba0717e67ac4852b4f68631b1b1139))
* remove session and thread message rate caps ([#440](https://github.com/flopwire/flopwire/issues/440)) ([7e06380](https://github.com/flopwire/flopwire/commit/7e063804318e7f8b6a070fc76ac05f8f1e237f01))
* report historical hook shim failures in setup ([8023e17](https://github.com/flopwire/flopwire/commit/8023e172ecbd7e794e732a3c57b62b4c4b994797))
* report incomplete CLI retrieval with exit status 2 ([0ececde](https://github.com/flopwire/flopwire/commit/0ececde7f520f56c1242fce4223e27b321194382))
* retain read scope in grouped grep continuations ([d6545fc](https://github.com/flopwire/flopwire/commit/d6545fcc936f1db87baab23beb8031bb222d0825))
* retain required terms in keyword search fallback ([5e14a6d](https://github.com/flopwire/flopwire/commit/5e14a6d6be6fe2671355ab1e77d39d17169531f3))
* retain shared hook failures for setup diagnostics ([2120981](https://github.com/flopwire/flopwire/commit/2120981f2ad2d84b54a65cb6f2dabe9cf69d0949))
* **retrieval:** a write cut by the caller's cancel is context.Canceled ([2db67a1](https://github.com/flopwire/flopwire/commit/2db67a1c45c47bef691b9975cdf86e7446c198b3))
* **search:** apply metadata probes to fixed-string grep ([#465](https://github.com/flopwire/flopwire/issues/465)) ([05ab1f7](https://github.com/flopwire/flopwire/commit/05ab1f7bb5ec3841e5127f34518eea036fabcae9))
* **search:** mark empty incomplete MCP results as errors ([#332](https://github.com/flopwire/flopwire/issues/332)) ([326478e](https://github.com/flopwire/flopwire/commit/326478e35acd73637a9a60daf6fa034e1aaf2f14))
* **search:** narrow scoped continuation candidates before text scan ([#277](https://github.com/flopwire/flopwire/issues/277)) ([3bf2205](https://github.com/flopwire/flopwire/commit/3bf2205914c117c7a5ca0ae270c4dabe0c7c9fec))
* **search:** preserve caller cancellation after visiting rows ([#399](https://github.com/flopwire/flopwire/issues/399)) ([1472fa1](https://github.com/flopwire/flopwire/commit/1472fa18cdcaefc667b552fa0663513fd83e0113))
* **server:** widen messages.text statistics so scoped grep intersects indexes ([#425](https://github.com/flopwire/flopwire/issues/425)) ([fc3d637](https://github.com/flopwire/flopwire/commit/fc3d63722007e636eb3cce994fbcf067d1b5d844))
* **setup:** Devin's --check names a command the binary on PATH lacks ([89ab8e9](https://github.com/flopwire/flopwire/commit/89ab8e94f19f69acb4b66483f7fc5cde1761f912))
* **setup:** judge the agent running by ping, not status ([4e8f7f7](https://github.com/flopwire/flopwire/commit/4e8f7f7e3e9f8252bd1c971cb323f46298e11e54))
* **setup:** only report a stale flopwire marketplace, never remove it ([910c8c2](https://github.com/flopwire/flopwire/commit/910c8c2171c18a13ad6bfefbd07987bdd38f1aba))
* **setup:** remove plugins despite invalid search configuration ([4797b0a](https://github.com/flopwire/flopwire/commit/4797b0abfd12623b6fa628eb1c8460e951eeb3c4))
* **setup:** report any stale flopwire@flopwire install, also on install ([bc38d23](https://github.com/flopwire/flopwire/commit/bc38d23a5ca666a1e5b2493c67b64fbae2ca5771))
* **setup:** report shared search without requiring a local index ([d07fdd7](https://github.com/flopwire/flopwire/commit/d07fdd750ec8c9092b53da96a968298f53247855))
* **setup:** say when a running agent's credential is unknown ([17cdb51](https://github.com/flopwire/flopwire/commit/17cdb513a37e9a07d5079da7f64a4aebdd28c4fd))
* **setup:** show shared search without requiring a local index ([40b1475](https://github.com/flopwire/flopwire/commit/40b14759023e75df7984b91a201005d78c3d3f20))
* shorten Codex probe scratch dir for Unix sockets and match Go 1.27 JSON UTF-8 length ([#491](https://github.com/flopwire/flopwire/issues/491)) ([f0e29cd](https://github.com/flopwire/flopwire/commit/f0e29cd6f44f1f0df79d146965ce8fbe5dc53175))
* show repository identity separately from worktree labels ([468de97](https://github.com/flopwire/flopwire/commit/468de9737c9e9ef0502e3f38739d63f46782c010))
* stabilize Codex presence probing and defer busy wakes ([#489](https://github.com/flopwire/flopwire/issues/489)) ([4cba73d](https://github.com/flopwire/flopwire/commit/4cba73d2a4a6ae1111e6c5b2c744e5ae37e81aec))
* **store:** preserve the deployed bus schema through a forward upgrade ([c99a87d](https://github.com/flopwire/flopwire/commit/c99a87d22fe8a83fc07766cdab826260d46ca885))
* sweep of plausible review findings ([#112](https://github.com/flopwire/flopwire/issues/112)-[#146](https://github.com/flopwire/flopwire/issues/146)) ([a715160](https://github.com/flopwire/flopwire/commit/a715160a9e45b40ff13942646053ca70c1feeb71))
* **sync:** address independent cooldown review findings ([54f06f4](https://github.com/flopwire/flopwire/commit/54f06f4c9a1f10182776c543670ec760daaa49a8))
* **sync:** bind credential updates to the initial device ([#190](https://github.com/flopwire/flopwire/issues/190)) ([38bf9db](https://github.com/flopwire/flopwire/commit/38bf9db74f12ef8b29b5437f994fa8daf96796f8))
* **sync:** classify canceled request logs ([#264](https://github.com/flopwire/flopwire/issues/264)) ([13b66f7](https://github.com/flopwire/flopwire/commit/13b66f7b0f6506a856d8b6d9721bd69401861bf9))
* **sync:** classify growth before applying indexed byte bounds ([#412](https://github.com/flopwire/flopwire/issues/412)) ([64a64a1](https://github.com/flopwire/flopwire/commit/64a64a187dc503dab319195234275ed98add6676))
* **sync:** keep upload drain responsive to cancellation ([9ac084d](https://github.com/flopwire/flopwire/commit/9ac084db78947850b4e5edc2d66fcb0fc337b04b))
* **sync:** reconcile restrictions when policy scopes exceed bounds ([#186](https://github.com/flopwire/flopwire/issues/186)) ([1b998e7](https://github.com/flopwire/flopwire/commit/1b998e795a379c72e21e1ce35cdfe1355f6ba47e))
* **sync:** respect Retry-After and preserve cooldowns across hooks ([4e2dec8](https://github.com/flopwire/flopwire/commit/4e2dec8a754c2f0c2e473edecd32d4298eb93d85))
* upload verified CASS snapshots without reopening exports ([df214b4](https://github.com/flopwire/flopwire/commit/df214b4433753a0ad174d7222e5d7f1f8af292da))
* **vendorcloud:** a Claude event without sequence_num is skipped ([1d15ca1](https://github.com/flopwire/flopwire/commit/1d15ca16e3fcfe9b64cd02af537ddee8d8566664))


### Performance Improvements

* **agent:** bound Cowork child evidence discovery ([#293](https://github.com/flopwire/flopwire/issues/293)) ([c9bab6a](https://github.com/flopwire/flopwire/commit/c9bab6a65e2aa39bd27a66a6f2c96155cd98c55b))
* **agent:** reuse extraction contracts within each polling pass ([#301](https://github.com/flopwire/flopwire/issues/301)) ([63a485f](https://github.com/flopwire/flopwire/commit/63a485f974d2ab5c5eafeb061db39ee5c2b8ceef))
* **agent:** scan captured Cowork families once per refresh ([8e26031](https://github.com/flopwire/flopwire/commit/8e260312f3ea94044d76e21e7da0486a0f6d0e9a))
* append changed opencode session export records ([e319764](https://github.com/flopwire/flopwire/commit/e319764e348651d124d0d05f18944bc34712f9d5))
* append changed opencode session exports ([634dbfe](https://github.com/flopwire/flopwire/commit/634dbfe4813b040922631e4eaeac65d6260b2b33))
* **backup:** copy verified objects with bounded workers ([#259](https://github.com/flopwire/flopwire/issues/259)) ([4425923](https://github.com/flopwire/flopwire/commit/4425923cdb91472bf354001c8f661f1302683167))
* **cowork:** reduce fresh metadata read allocations ([#307](https://github.com/flopwire/flopwire/issues/307)) ([f9124cd](https://github.com/flopwire/flopwire/commit/f9124cdadb38688cb708ae3b2e5d303a112ae61f))
* **devicesync:** sync a live Devin session by appends, not whole exports ([7cf143e](https://github.com/flopwire/flopwire/commit/7cf143ed636f102d32c437bc22cffdfe1903a67d)), refs [#150](https://github.com/flopwire/flopwire/issues/150)
* **devin:** append to a session's export as it grows (devin-export@2) ([740a27d](https://github.com/flopwire/flopwire/commit/740a27d2e7f9aa52449423fb9c3431204e8a9b63)), refs [#150](https://github.com/flopwire/flopwire/issues/150)
* **devin:** sync a live Devin session by appended exports ([e17198a](https://github.com/flopwire/flopwire/commit/e17198ab4e0c690ff241b9f88f4e69c27fe19db9))
* grep's conversation step leaves since to the messages ([207efd5](https://github.com/flopwire/flopwire/commit/207efd5fc485ebbc80e5a10556741ae8d9d1856b))
* grep's conversation step leaves since to the messages ([5432d77](https://github.com/flopwire/flopwire/commit/5432d77b61a9814ac71f16898389adf07745ac82))
* **grep:** apply selective metadata before large text rechecks ([#250](https://github.com/flopwire/flopwire/issues/250)) ([e55b9a6](https://github.com/flopwire/flopwire/commit/e55b9a60c3e0f24572372b94801242ab9d18050f))
* **grep:** batch sparse continuation verification ([#378](https://github.com/flopwire/flopwire/issues/378)) ([31bf1ae](https://github.com/flopwire/flopwire/commit/31bf1aea61337f5e32e96891b646dcbf0aecbb0a))
* **grep:** combine folded literal alternatives ([#334](https://github.com/flopwire/flopwire/issues/334)) ([b023efa](https://github.com/flopwire/flopwire/commit/b023efa16394b05dd77dd616dc3bea2867e785e9))
* **grep:** let since narrow the conversation prefilter ([576bbba](https://github.com/flopwire/flopwire/commit/576bbbadec61c9d638ecb14249477d8127ba2a20))
* **grep:** narrow the conversation step by since ([3597acc](https://github.com/flopwire/flopwire/commit/3597acc469c2b8ef59c3b0b3fdf1b506d31b3275)), refs [#165](https://github.com/flopwire/flopwire/issues/165)
* **localindex:** avoid per-row retained-root prefix allocations ([#302](https://github.com/flopwire/flopwire/issues/302)) ([b9a4240](https://github.com/flopwire/flopwire/commit/b9a4240b7f3c90e7d1f7c10542b2206c60f27dc2))
* **localindex:** avoid retaining messages during streaming replay ([#368](https://github.com/flopwire/flopwire/issues/368)) ([d56df61](https://github.com/flopwire/flopwire/commit/d56df61cdfd7e131d8085a90ec9b5c1fa123f772))
* **localindex:** batch Cowork child evidence scans by verified parents ([fb76ac0](https://github.com/flopwire/flopwire/commit/fb76ac0e354259ddb155c31a13cf7f77c3932050))
* **localindex:** preserve checkpoints across public StartGeneration ([#374](https://github.com/flopwire/flopwire/issues/374)) ([235d215](https://github.com/flopwire/flopwire/commit/235d215156edb8cfacf6006b73e7312e5d2b35f1))
* **localindex:** preserve evidence checkpoints across EnsureSource ([#370](https://github.com/flopwire/flopwire/issues/370)) ([dad424a](https://github.com/flopwire/flopwire/commit/dad424a61bbb82e49c587853e858c1e7dc3eb7c2))
* **localindex:** preserve evidence checkpoints across placement saves ([#369](https://github.com/flopwire/flopwire/issues/369)) ([8cd6f2f](https://github.com/flopwire/flopwire/commit/8cd6f2f5a270276a80d17067b829be65f1130864))
* **localindex:** reuse bounded full-replay decode scratch ([#386](https://github.com/flopwire/flopwire/issues/386)) ([7fddb46](https://github.com/flopwire/flopwire/commit/7fddb4643fc571aa45e293a98e616846fcf0fdd2))
* **localindex:** reuse transaction-local evidence prefixes ([#340](https://github.com/flopwire/flopwire/issues/340)) ([e8f06e5](https://github.com/flopwire/flopwire/commit/e8f06e5e2a236a8d50a046b6dfe1c5d954e68ab1))
* **localindex:** scan only fields used by change projection ([#325](https://github.com/flopwire/flopwire/issues/325)) ([6c4abf5](https://github.com/flopwire/flopwire/commit/6c4abf5b483f6a35fd7e3d6c49c06f8b9fd37e8b))
* narrow grep to the filtered conversations before the trigram scan ([a30524b](https://github.com/flopwire/flopwire/commit/a30524b78b2e7bec38097562a1e7009882ba3434))
* narrow grep to the filtered conversations before the trigram scan ([801d880](https://github.com/flopwire/flopwire/commit/801d88004ee7ad441bf28c88ddb489ab625c4eed))
* narrow grep to the filtered conversations before the trigram scan ([aad1132](https://github.com/flopwire/flopwire/commit/aad113299a983246f0f0543e88c9dd81324f41d3))
* **search:** factor Unicode folded literal candidates ([#292](https://github.com/flopwire/flopwire/issues/292)) ([e5f334f](https://github.com/flopwire/flopwire/commit/e5f334fcac64ff4955d8ebbbde262418ced50e89))
* **search:** hydrate ordered grep candidates by page ([#245](https://github.com/flopwire/flopwire/issues/245)) ([af87e78](https://github.com/flopwire/flopwire/commit/af87e7804cab16a03c32b6208289744815328e0a))
* **search:** prefilter tool-call trigram rechecks by kind ([#298](https://github.com/flopwire/flopwire/issues/298)) ([11d0581](https://github.com/flopwire/flopwire/commit/11d0581446c896a323a41048e4a3f0bebc223f55))
* **search:** preserve required literal spans in regex candidates ([#249](https://github.com/flopwire/flopwire/issues/249)) ([75c07ac](https://github.com/flopwire/flopwire/commit/75c07ac722243cfbee2d19a1e07f689e4f16cb2e))
* **search:** use column detail for new trigram indexes ([#400](https://github.com/flopwire/flopwire/issues/400)) ([3ca5820](https://github.com/flopwire/flopwire/commit/3ca5820b8f088af397c13837d31b7250ae12fa73))
* **sync:** skip proven settled file turns before authorization ([#296](https://github.com/flopwire/flopwire/issues/296)) ([85cd1ec](https://github.com/flopwire/flopwire/commit/85cd1ec668ce3a30d5948129430b94c12c371760))
* trim agent guidance using native argument schemas ([#327](https://github.com/flopwire/flopwire/issues/327)) ([ad1d09e](https://github.com/flopwire/flopwire/commit/ad1d09e0fe37945f94d8d6d8333a581c24ea6793))

## [0.6.5](https://github.com/flopwire/flopwire/compare/v0.6.4...v0.6.5) (2026-12-20)


### Dependencies

* bump Go minor/patch dependencies ([#496](https://github.com/flopwire/flopwire/issues/496))
* bump web `@types/react`, `@vitejs/plugin-react`, `vite` and rebuild embedded web assets ([#497](https://github.com/flopwire/flopwire/issues/497))
* bump web `jsdom` from 30.1.3 to 31.3.0 ([#498](https://github.com/flopwire/flopwire/issues/498))
* bump GitHub Actions (`actions/create-github-app-token` 3.4.0, `docker/login-action` 4) ([#499](https://github.com/flopwire/flopwire/issues/499), [#500](https://github.com/flopwire/flopwire/issues/500))

## [0.6.4](https://github.com/flopwire/flopwire/compare/v0.6.3...v0.6.4) (2026-12-18)


### Bug Fixes

* **agent:** decouple Antigravity catalog locking and refresh on WAL churn ([#495](https://github.com/flopwire/flopwire/issues/495)) ([4c1bc8d](https://github.com/flopwire/flopwire/commit/4c1bc8d1a81400544b11d5f421d80a6513dd3d8d))
* shorten Codex probe scratch dir for Unix sockets and match Go 1.27 JSON UTF-8 length ([#491](https://github.com/flopwire/flopwire/issues/491)) ([f0e29cd](https://github.com/flopwire/flopwire/commit/f0e29cd6f44f1f0df79d146965ce8fbe5dc53175))

## [0.6.3](https://github.com/flopwire/flopwire/compare/v0.6.2...v0.6.3) (2026-12-13)


### Bug Fixes

* stabilize Codex presence probing and defer busy wakes ([#489](https://github.com/flopwire/flopwire/issues/489)) ([4cba73d](https://github.com/flopwire/flopwire/commit/4cba73d2a4a6ae1111e6c5b2c744e5ae37e81aec))

## [0.6.2](https://github.com/flopwire/flopwire/compare/v0.6.1...v0.6.2) (2026-12-04)


### Bug Fixes

* exit flopwire mcp on SIGTERM while stdin stays open ([#483](https://github.com/flopwire/flopwire/issues/483)) ([42d49cb](https://github.com/flopwire/flopwire/commit/42d49cb9fe690ec386541c31472bea89f4d114f3))

## [0.6.1](https://github.com/flopwire/flopwire/compare/v0.6.0...v0.6.1) (2026-11-28)


### Bug Fixes

* **agent:** refresh the Antigravity catalog before upload admission ([#481](https://github.com/flopwire/flopwire/issues/481)) ([f2b4dc3](https://github.com/flopwire/flopwire/commit/f2b4dc37a3962df4c2eb4b55b19f1a501449137a))

## [0.6.0](https://github.com/flopwire/flopwire/compare/v0.5.2...v0.6.0) (2026-11-28)


### Features

* wake idle Antigravity conversations in tmux ([#478](https://github.com/flopwire/flopwire/issues/478)) ([f87b458](https://github.com/flopwire/flopwire/commit/f87b458df0967d2924d8d5516e71b6646b6fcac9))

## [0.5.2](https://github.com/flopwire/flopwire/compare/v0.5.1...v0.5.2) (2026-11-27)


### Bug Fixes

* refresh unresolved Antigravity reply recipients and references ([#474](https://github.com/flopwire/flopwire/issues/474)) ([69bf640](https://github.com/flopwire/flopwire/commit/69bf640058ba0717e67ac4852b4f68631b1b1139))

## [0.5.1](https://github.com/flopwire/flopwire/compare/v0.5.0...v0.5.1) (2026-11-26)


### Bug Fixes

* preserve Antigravity subagent lineage in the shared index ([#471](https://github.com/flopwire/flopwire/issues/471)) ([14995fb](https://github.com/flopwire/flopwire/commit/14995fb4dcb3603b8c3c2d4cd3f133fdffa3dd8a))
* preserve JSON structure when masking assignments ([#473](https://github.com/flopwire/flopwire/issues/473)) ([a9c811f](https://github.com/flopwire/flopwire/commit/a9c811fb7aaf4c421ebb923088c0946b2205757c))
* refresh Antigravity workspace placement for messaging ([#470](https://github.com/flopwire/flopwire/issues/470)) ([7f8e8c6](https://github.com/flopwire/flopwire/commit/7f8e8c68fd93a3259c0e7203c00bd07d1200428d))

## [0.5.0](https://github.com/flopwire/flopwire/compare/v0.4.3...v0.5.0) (2026-11-24)


### Features

* support Google Antigravity CLI sessions ([#468](https://github.com/flopwire/flopwire/issues/468)) ([fa73401](https://github.com/flopwire/flopwire/commit/fa7340129efedca517325af06bd2ddf076e5485d))

## [0.4.3](https://github.com/flopwire/flopwire/compare/v0.4.2...v0.4.3) (2026-11-16)


### Bug Fixes

* **search:** apply metadata probes to fixed-string grep ([#465](https://github.com/flopwire/flopwire/issues/465)) ([05ab1f7](https://github.com/flopwire/flopwire/commit/05ab1f7bb5ec3841e5127f34518eea036fabcae9))

## [0.4.2](https://github.com/flopwire/flopwire/compare/v0.4.1...v0.4.2) (2026-11-14)


### Bug Fixes

* **agent:** avoid unrelated desktop discovery during capture authorization ([#463](https://github.com/flopwire/flopwire/issues/463)) ([63d8f48](https://github.com/flopwire/flopwire/commit/63d8f48e19c6b46d351bc8294d915b6c8a9cedf1))

## [0.4.1](https://github.com/flopwire/flopwire/compare/v0.4.0...v0.4.1) (2026-11-14)


### Bug Fixes

* complete messaging polls after presence changes ([#459](https://github.com/flopwire/flopwire/issues/459)) ([7cb5076](https://github.com/flopwire/flopwire/commit/7cb50763cd4f22f7ec86529ac8be623542cdeb23))

## [0.4.0](https://github.com/flopwire/flopwire/compare/v0.3.0...v0.4.0) (2026-11-13)


### Features

* automate verified off-site backups with restic ([#453](https://github.com/flopwire/flopwire/issues/453)) ([fc821b3](https://github.com/flopwire/flopwire/commit/fc821b38a757f06c5d9f5fced61ad3d68556e1e8))


### Bug Fixes

* make parse backlog admission threshold configurable ([#455](https://github.com/flopwire/flopwire/issues/455)) ([0accb3c](https://github.com/flopwire/flopwire/commit/0accb3cc7b98a1f5005ef1d723056a8f47e5431d))
* poll overflowing hot transcripts fairly ([#457](https://github.com/flopwire/flopwire/issues/457)) ([ee2e0b2](https://github.com/flopwire/flopwire/commit/ee2e0b29d35f2232e02d4872cc6f6344a664f868))
* preserve server disk headroom during backup staging ([#454](https://github.com/flopwire/flopwire/issues/454)) ([09a65cc](https://github.com/flopwire/flopwire/commit/09a65cccacda1365e37dd763e8dadf3c04020d54))

## [0.3.0](https://github.com/flopwire/flopwire/compare/v0.2.3...v0.3.0) (2026-10-26)


### Features

* require explicit intent for native session wakes ([#441](https://github.com/flopwire/flopwire/issues/441)) ([924014c](https://github.com/flopwire/flopwire/commit/924014c8e89fa5c3a40640a5757adfc1fff479ed))


### Bug Fixes

* **e2e:** measure initial corpus sync from fixed snapshots ([#426](https://github.com/flopwire/flopwire/issues/426)) ([14101bc](https://github.com/flopwire/flopwire/commit/14101bc8e5b24d544d066780a995c967fd72c1a4))
* remove session and thread message rate caps ([#440](https://github.com/flopwire/flopwire/issues/440)) ([7e06380](https://github.com/flopwire/flopwire/commit/7e063804318e7f8b6a070fc76ac05f8f1e237f01))

## [0.2.3](https://github.com/flopwire/flopwire/compare/v0.2.2...v0.2.3) (2026-10-19)


### Bug Fixes

* **agent:** yield before locking the recovery scope ([#423](https://github.com/flopwire/flopwire/issues/423)) ([fe1d5d9](https://github.com/flopwire/flopwire/commit/fe1d5d9cda16e4ad6f2873dd6b83d1d9adfd769d))
* **e2e:** use the pinned MinIO image from compose.yaml ([#416](https://github.com/flopwire/flopwire/issues/416)) ([9e4f579](https://github.com/flopwire/flopwire/commit/9e4f5797c78eb3b0087e4bd2f5da771cffc1203e))
* **server:** widen messages.text statistics so scoped grep intersects indexes ([#425](https://github.com/flopwire/flopwire/issues/425)) ([fc3d637](https://github.com/flopwire/flopwire/commit/fc3d63722007e636eb3cce994fbcf067d1b5d844))
* **sync:** classify growth before applying indexed byte bounds ([#412](https://github.com/flopwire/flopwire/issues/412)) ([64a64a1](https://github.com/flopwire/flopwire/commit/64a64a187dc503dab319195234275ed98add6676))

## [0.2.2](https://github.com/flopwire/flopwire/compare/v0.2.1...v0.2.2) (2026-10-18)


### Bug Fixes

* **mcp:** clarify agent tool purposes and discovery wording ([#408](https://github.com/flopwire/flopwire/issues/408)) ([8cd6e44](https://github.com/flopwire/flopwire/commit/8cd6e44e3655946410be256962ee3a36f73eaeee))

## [0.2.1](https://github.com/flopwire/flopwire/compare/v0.2.0...v0.2.1) (2026-10-18)


### Bug Fixes

* clarify history and coordination in agent discovery copy ([#405](https://github.com/flopwire/flopwire/issues/405)) ([deb2bac](https://github.com/flopwire/flopwire/commit/deb2bacdbdb3c8acc22c62838922fa865c407fe2))
* **devicesync:** remove the legacy canonical tail layout ([#402](https://github.com/flopwire/flopwire/issues/402)) ([33c2341](https://github.com/flopwire/flopwire/commit/33c2341b814041509471e81acea7ff8581451a54))
* **search:** preserve caller cancellation after visiting rows ([#399](https://github.com/flopwire/flopwire/issues/399)) ([1472fa1](https://github.com/flopwire/flopwire/commit/1472fa18cdcaefc667b552fa0663513fd83e0113))


### Performance Improvements

* **search:** use column detail for new trigram indexes ([#400](https://github.com/flopwire/flopwire/issues/400)) ([3ca5820](https://github.com/flopwire/flopwire/commit/3ca5820b8f088af397c13837d31b7250ae12fa73))

## [0.2.0](https://github.com/flopwire/flopwire/compare/v0.1.0...v0.2.0) (2026-10-18)


### Features

* **agent:** default new connected installations to minimal storage ([#278](https://github.com/flopwire/flopwire/issues/278)) ([04f9831](https://github.com/flopwire/flopwire/commit/04f983106649233df026d85df234ffa14ba3007b))
* **agent:** explicitly assign legacy upload queue ownership ([#283](https://github.com/flopwire/flopwire/issues/283)) ([54712c7](https://github.com/flopwire/flopwire/commit/54712c7f8f4069800de95646c60e483d211100f3))
* **agent:** expose local work and CPU diagnostics ([#299](https://github.com/flopwire/flopwire/issues/299)) ([8b30be3](https://github.com/flopwire/flopwire/commit/8b30be359b40fbe4de93aa512cf78f16ea1585d9))
* **change:** find sessions from captured commit evidence ([#256](https://github.com/flopwire/flopwire/issues/256)) ([1b29932](https://github.com/flopwire/flopwire/commit/1b299329471b68d8c63a07d057da8e0a99693d68))
* **cli:** name commit evidence lookup trace ([#333](https://github.com/flopwire/flopwire/issues/333)) ([898e3f6](https://github.com/flopwire/flopwire/commit/898e3f6d080ca5feb5bd5b28f5f2a77c369b5f3b))
* compact MCP coverage with full detail access ([#329](https://github.com/flopwire/flopwire/issues/329)) ([bf8903c](https://github.com/flopwire/flopwire/commit/bf8903c5f30adcbd9fc000ec8042d5a0e6aa1e77))
* **console:** match the admin console to the homepage design ([#345](https://github.com/flopwire/flopwire/issues/345)) ([9ddc138](https://github.com/flopwire/flopwire/commit/9ddc138052c3194c26ad29aa105855b9a6be3e9b))
* **hook:** add bounded private delivery diagnostics ([#312](https://github.com/flopwire/flopwire/issues/312)) ([c89f915](https://github.com/flopwire/flopwire/commit/c89f9158b3e2376d8af4bb928c35ccdabaa8c565))
* **install:** curl installer at flopwire.com/install.sh ([#387](https://github.com/flopwire/flopwire/issues/387)) ([bb92921](https://github.com/flopwire/flopwire/commit/bb92921d43555c6744835d03d0f711a3a4f0cb36))
* **landing:** publish messaging and shared history homepage ([#326](https://github.com/flopwire/flopwire/issues/326)) ([44e8283](https://github.com/flopwire/flopwire/commit/44e828341999da2bbe3593183b4727f23c27efdd))
* **mcp:** add contextual next actions to tool results ([#328](https://github.com/flopwire/flopwire/issues/328)) ([17c10b1](https://github.com/flopwire/flopwire/commit/17c10b17a0ec6f8fe5d7d4c1ba972c271f1d5ddc))
* **messaging:** add explicit retries for ended recipient sessions ([#319](https://github.com/flopwire/flopwire/issues/319)) ([36184a4](https://github.com/flopwire/flopwire/commit/36184a4a3e010f1fb1dd3abda9de51e74708e164))
* read recent repository coordination threads ([90734a7](https://github.com/flopwire/flopwire/commit/90734a74aebc5e3ca44d165a5c340b4bad42de9b))
* **release:** publish binaries and the server image on each tag ([#342](https://github.com/flopwire/flopwire/issues/342)) ([2a126c1](https://github.com/flopwire/flopwire/commit/2a126c1aa468d99f704ad5ba8372b01556511593))
* **search:** add opt-in bounded hosted grep continuations ([#276](https://github.com/flopwire/flopwire/issues/276)) ([7a9d7a0](https://github.com/flopwire/flopwire/commit/7a9d7a0eadcffa2f8533480caa6aa9ad50fc401b))
* **upgrade:** flopwire upgrade, and a notice when a newer release exists ([#394](https://github.com/flopwire/flopwire/issues/394)) ([44b173f](https://github.com/flopwire/flopwire/commit/44b173fce547ba87b589a204a30744b5029d203e))


### Bug Fixes

* **agent:** bind cached collection policy to authority and pause unknown collection ([#275](https://github.com/flopwire/flopwire/issues/275)) ([18e3c04](https://github.com/flopwire/flopwire/commit/18e3c04c2b31c442cc88799990b957e4068b4143))
* **agent:** keep companion ownership across indexing order ([#395](https://github.com/flopwire/flopwire/issues/395)) ([8503a90](https://github.com/flopwire/flopwire/commit/8503a90be6b5473940278d78a671ef102015b430))
* **agent:** preserve delegated once execution contract ([#273](https://github.com/flopwire/flopwire/issues/273)) ([0051939](https://github.com/flopwire/flopwire/commit/0051939a36eed2a7d186c6d2f446fc343b71bd7a))
* **agent:** prevent persisted upload queues crossing authorities ([#282](https://github.com/flopwire/flopwire/issues/282)) ([c66aa9a](https://github.com/flopwire/flopwire/commit/c66aa9a346526228f65335ce61f0103555d6368c))
* **agent:** remove the prepare-legacy-tails and assign-legacy-queue commands ([#379](https://github.com/flopwire/flopwire/issues/379)) ([01eb7fc](https://github.com/flopwire/flopwire/commit/01eb7fc432b60346536a4f8c5b6cd44f8155f285))
* **agent:** settle deleted worktrees before one-shot completion ([#280](https://github.com/flopwire/flopwire/issues/280)) ([21ca078](https://github.com/flopwire/flopwire/commit/21ca07869eff0bb13a886b7ac79add4a4c67f7dc))
* avoid duplicate OpenCode messaging instructions ([#323](https://github.com/flopwire/flopwire/issues/323)) ([e2f707a](https://github.com/flopwire/flopwire/commit/e2f707a1d750c91a171494bfb4662f501797c648))
* bound repository labels to returned session sources ([8e2d6ca](https://github.com/flopwire/flopwire/commit/8e2d6ca5bdbd6668964e9f38024803f549b88426))
* bound repository labels to returned session sources ([cb93b45](https://github.com/flopwire/flopwire/commit/cb93b45d72ee567178d1d6717e1d958db0c3de5a))
* bound repository labels to returned session sources ([a945f68](https://github.com/flopwire/flopwire/commit/a945f68c6a0bb1a5429d5bda5a1b2a7d85394127))
* bound repository labels to returned session sources ([781cea2](https://github.com/flopwire/flopwire/commit/781cea22e62e171500e7f0b73bd9782acb0bb188))
* **change:** accept expanded repository scopes ([#286](https://github.com/flopwire/flopwire/issues/286)) ([40fe260](https://github.com/flopwire/flopwire/commit/40fe2601729152978183c8140d3582c4cfa2cb7c))
* **change:** drain commit evidence without lookup requests ([#260](https://github.com/flopwire/flopwire/issues/260)) ([fa6bd30](https://github.com/flopwire/flopwire/commit/fa6bd309f356d3c6b2835c08267a19094dd117b0))
* **change:** preserve unique evidence during local upgrade ([#258](https://github.com/flopwire/flopwire/issues/258)) ([2c1959e](https://github.com/flopwire/flopwire/commit/2c1959eeb593da526516b35b65ae8cfa02193631))
* **cli:** exit successfully for top-level help ([#290](https://github.com/flopwire/flopwire/issues/290)) ([1ff3a82](https://github.com/flopwire/flopwire/commit/1ff3a82051a2bfadf082e5b888cf8238d840954b))
* **codex:** forward the custom daemon socket to MCP ([#382](https://github.com/flopwire/flopwire/issues/382)) ([1d1617a](https://github.com/flopwire/flopwire/commit/1d1617aa32758f448cb004da277fddf9582443f9))
* **console:** align login copy with the homepage; raise input edge contrast ([#376](https://github.com/flopwire/flopwire/issues/376)) ([5aa8af0](https://github.com/flopwire/flopwire/commit/5aa8af00aa46e97aea82e1e4e9ee8c407ca47bea))
* correct messaging recovery feedback ([#324](https://github.com/flopwire/flopwire/issues/324)) ([8a725a5](https://github.com/flopwire/flopwire/commit/8a725a5f2ca13a87c4309a0437c61baf0f105567))
* distinguish repository identity from worktree labels ([b3f0049](https://github.com/flopwire/flopwire/commit/b3f00490b2a74dea2d225306e41fa9c60513be20))
* distinguish setup inspection from session readiness ([#315](https://github.com/flopwire/flopwire/issues/315)) ([01e6449](https://github.com/flopwire/flopwire/commit/01e64491c636dd485de9b8907d720a70b188ba04))
* **grep:** avoid suggesting timeouts above the maximum ([#373](https://github.com/flopwire/flopwire/issues/373)) ([40e4010](https://github.com/flopwire/flopwire/commit/40e4010fdfcdfee1b7eaaa1770c3fe1b25ce646a))
* **grep:** execute unindexed queries within explicit sessions ([#266](https://github.com/flopwire/flopwire/issues/266)) ([883a467](https://github.com/flopwire/flopwire/commit/883a467f427be88f05a58c2751a08f1cb30e6d86))
* **grep:** mark unproductive MCP timeouts as errors ([#265](https://github.com/flopwire/flopwire/issues/265)) ([007c29a](https://github.com/flopwire/flopwire/commit/007c29a9fa19adfb7e8ddba465e5738adeb6bc9f))
* **grep:** stream large filtered cohorts for finite alternatives ([#349](https://github.com/flopwire/flopwire/issues/349)) ([574d45c](https://github.com/flopwire/flopwire/commit/574d45c83614d952198b1816a74d7f7d4227a148))
* guide commit lookup through captured evidence ([#263](https://github.com/flopwire/flopwire/issues/263)) ([9761395](https://github.com/flopwire/flopwire/commit/976139598af5c541ceba5b1a2d67dbf6cabbaf45))
* guide interpretation of missing history coverage ([#318](https://github.com/flopwire/flopwire/issues/318)) ([653319c](https://github.com/flopwire/flopwire/commit/653319c4a422b9b767058ced29e0f3dcb1ba78cc))
* **http:** preserve responses after maximum retrieval budget ([#348](https://github.com/flopwire/flopwire/issues/348)) ([5f1d031](https://github.com/flopwire/flopwire/commit/5f1d031f54e4933f6171deca02207697d90b9424))
* identify grep startup timeouts and avoid session sorting ([d907263](https://github.com/flopwire/flopwire/commit/d907263e2d1fce9f1dc7c46c5109002bd0a54472))
* **ingest:** anchor Cowork historical source traversal ([#322](https://github.com/flopwire/flopwire/issues/322)) ([3191834](https://github.com/flopwire/flopwire/commit/319183469f1996e97cb6f657b7b8ef9dc06c6dfe))
* keep required terms during lexical search fallback ([61957b7](https://github.com/flopwire/flopwire/commit/61957b7828d3d53868c12d90d48029d259bf58c2))
* **landing:** add favicon compatibility assets ([#396](https://github.com/flopwire/flopwire/issues/396)) ([771aa56](https://github.com/flopwire/flopwire/commit/771aa561b1c5eb191a9faaa40e220e7d95852123))
* **localindex:** refresh commit evidence for every tool input ([#335](https://github.com/flopwire/flopwire/issues/335)) ([18e8255](https://github.com/flopwire/flopwire/commit/18e825513b865542b2fdab2cd527adaea659cd83))
* make incomplete CLI searches detectable ([791981e](https://github.com/flopwire/flopwire/commit/791981e71aa8324168e5a3405c91bbb45b787583))
* **mcp:** diagnose live processes using replaced executables ([#246](https://github.com/flopwire/flopwire/issues/246)) ([e44ef26](https://github.com/flopwire/flopwire/commit/e44ef265289854506ce762b86cc063fffa401930))
* **mcp:** resolve repositories from the calling session ([#247](https://github.com/flopwire/flopwire/issues/247)) ([3350127](https://github.com/flopwire/flopwire/commit/33501273c320600cbcb2549387a4319ee7855c41))
* **messaging:** explain acceptance and ended session recovery ([#317](https://github.com/flopwire/flopwire/issues/317)) ([1f7988f](https://github.com/flopwire/flopwire/commit/1f7988feb317cd4783ae8c8f15ac41799de61ec2))
* **messaging:** honor stopped Claude parent turns ([#244](https://github.com/flopwire/flopwire/issues/244)) ([30092eb](https://github.com/flopwire/flopwire/commit/30092ebc8e91ac32a6b7571c47322365d5e69576))
* **messaging:** isolate retained inboxes by server and device ([#274](https://github.com/flopwire/flopwire/issues/274)) ([9685b4d](https://github.com/flopwire/flopwire/commit/9685b4d2b5e4a50879036dc7d9eb017108101139))
* **messaging:** resolve shared reference excerpts with receiver authority ([#267](https://github.com/flopwire/flopwire/issues/267)) ([b4f4bb5](https://github.com/flopwire/flopwire/commit/b4f4bb5ec1cf9523db827f5775273239aa140b7b))
* preserve retained repository scope without a full index ([#272](https://github.com/flopwire/flopwire/issues/272)) ([a060f20](https://github.com/flopwire/flopwire/commit/a060f20258d3496c6f6a051a7d426884b2eb4ed1))
* **probe:** forward hook output before confirmation ([#310](https://github.com/flopwire/flopwire/issues/310)) ([eb58bb4](https://github.com/flopwire/flopwire/commit/eb58bb48f2ebbfeb3dc791ff1e4725cf77f2d9d5))
* **probe:** match Codex token refresh precedence ([#289](https://github.com/flopwire/flopwire/issues/289)) ([666b02e](https://github.com/flopwire/flopwire/commit/666b02e6435e4dc01cb93a70b5d4ec09ab6f43f6))
* **raw:** refuse unverified local evidence substitutions ([#281](https://github.com/flopwire/flopwire/issues/281)) ([2008554](https://github.com/flopwire/flopwire/commit/2008554989332441158e74a60067732097886722))
* **read:** preserve cited lines within focus budgets ([#284](https://github.com/flopwire/flopwire/issues/284)) ([3fc0415](https://github.com/flopwire/flopwire/commit/3fc041537e2cc18f0ace9ba6661b3ffe80ca93bb))
* report incomplete CLI retrieval with exit status 2 ([0ececde](https://github.com/flopwire/flopwire/commit/0ececde7f520f56c1242fce4223e27b321194382))
* retain required terms in keyword search fallback ([5e14a6d](https://github.com/flopwire/flopwire/commit/5e14a6d6be6fe2671355ab1e77d39d17169531f3))
* **search:** mark empty incomplete MCP results as errors ([#332](https://github.com/flopwire/flopwire/issues/332)) ([326478e](https://github.com/flopwire/flopwire/commit/326478e35acd73637a9a60daf6fa034e1aaf2f14))
* **search:** narrow scoped continuation candidates before text scan ([#277](https://github.com/flopwire/flopwire/issues/277)) ([3bf2205](https://github.com/flopwire/flopwire/commit/3bf2205914c117c7a5ca0ae270c4dabe0c7c9fec))
* show repository identity separately from worktree labels ([468de97](https://github.com/flopwire/flopwire/commit/468de9737c9e9ef0502e3f38739d63f46782c010))
* **sync:** classify canceled request logs ([#264](https://github.com/flopwire/flopwire/issues/264)) ([13b66f7](https://github.com/flopwire/flopwire/commit/13b66f7b0f6506a856d8b6d9721bd69401861bf9))


### Performance Improvements

* **agent:** bound Cowork child evidence discovery ([#293](https://github.com/flopwire/flopwire/issues/293)) ([c9bab6a](https://github.com/flopwire/flopwire/commit/c9bab6a65e2aa39bd27a66a6f2c96155cd98c55b))
* **agent:** reuse extraction contracts within each polling pass ([#301](https://github.com/flopwire/flopwire/issues/301)) ([63a485f](https://github.com/flopwire/flopwire/commit/63a485f974d2ab5c5eafeb061db39ee5c2b8ceef))
* **backup:** copy verified objects with bounded workers ([#259](https://github.com/flopwire/flopwire/issues/259)) ([4425923](https://github.com/flopwire/flopwire/commit/4425923cdb91472bf354001c8f661f1302683167))
* **cowork:** reduce fresh metadata read allocations ([#307](https://github.com/flopwire/flopwire/issues/307)) ([f9124cd](https://github.com/flopwire/flopwire/commit/f9124cdadb38688cb708ae3b2e5d303a112ae61f))
* **grep:** apply selective metadata before large text rechecks ([#250](https://github.com/flopwire/flopwire/issues/250)) ([e55b9a6](https://github.com/flopwire/flopwire/commit/e55b9a60c3e0f24572372b94801242ab9d18050f))
* **grep:** batch sparse continuation verification ([#378](https://github.com/flopwire/flopwire/issues/378)) ([31bf1ae](https://github.com/flopwire/flopwire/commit/31bf1aea61337f5e32e96891b646dcbf0aecbb0a))
* **grep:** combine folded literal alternatives ([#334](https://github.com/flopwire/flopwire/issues/334)) ([b023efa](https://github.com/flopwire/flopwire/commit/b023efa16394b05dd77dd616dc3bea2867e785e9))
* **localindex:** avoid per-row retained-root prefix allocations ([#302](https://github.com/flopwire/flopwire/issues/302)) ([b9a4240](https://github.com/flopwire/flopwire/commit/b9a4240b7f3c90e7d1f7c10542b2206c60f27dc2))
* **localindex:** avoid retaining messages during streaming replay ([#368](https://github.com/flopwire/flopwire/issues/368)) ([d56df61](https://github.com/flopwire/flopwire/commit/d56df61cdfd7e131d8085a90ec9b5c1fa123f772))
* **localindex:** preserve checkpoints across public StartGeneration ([#374](https://github.com/flopwire/flopwire/issues/374)) ([235d215](https://github.com/flopwire/flopwire/commit/235d215156edb8cfacf6006b73e7312e5d2b35f1))
* **localindex:** preserve evidence checkpoints across EnsureSource ([#370](https://github.com/flopwire/flopwire/issues/370)) ([dad424a](https://github.com/flopwire/flopwire/commit/dad424a61bbb82e49c587853e858c1e7dc3eb7c2))
* **localindex:** preserve evidence checkpoints across placement saves ([#369](https://github.com/flopwire/flopwire/issues/369)) ([8cd6f2f](https://github.com/flopwire/flopwire/commit/8cd6f2f5a270276a80d17067b829be65f1130864))
* **localindex:** reuse bounded full-replay decode scratch ([#386](https://github.com/flopwire/flopwire/issues/386)) ([7fddb46](https://github.com/flopwire/flopwire/commit/7fddb4643fc571aa45e293a98e616846fcf0fdd2))
* **localindex:** reuse transaction-local evidence prefixes ([#340](https://github.com/flopwire/flopwire/issues/340)) ([e8f06e5](https://github.com/flopwire/flopwire/commit/e8f06e5e2a236a8d50a046b6dfe1c5d954e68ab1))
* **localindex:** scan only fields used by change projection ([#325](https://github.com/flopwire/flopwire/issues/325)) ([6c4abf5](https://github.com/flopwire/flopwire/commit/6c4abf5b483f6a35fd7e3d6c49c06f8b9fd37e8b))
* **search:** factor Unicode folded literal candidates ([#292](https://github.com/flopwire/flopwire/issues/292)) ([e5f334f](https://github.com/flopwire/flopwire/commit/e5f334fcac64ff4955d8ebbbde262418ced50e89))
* **search:** hydrate ordered grep candidates by page ([#245](https://github.com/flopwire/flopwire/issues/245)) ([af87e78](https://github.com/flopwire/flopwire/commit/af87e7804cab16a03c32b6208289744815328e0a))
* **search:** prefilter tool-call trigram rechecks by kind ([#298](https://github.com/flopwire/flopwire/issues/298)) ([11d0581](https://github.com/flopwire/flopwire/commit/11d0581446c896a323a41048e4a3f0bebc223f55))
* **search:** preserve required literal spans in regex candidates ([#249](https://github.com/flopwire/flopwire/issues/249)) ([75c07ac](https://github.com/flopwire/flopwire/commit/75c07ac722243cfbee2d19a1e07f689e4f16cb2e))
* **sync:** skip proven settled file turns before authorization ([#296](https://github.com/flopwire/flopwire/issues/296)) ([85cd1ec](https://github.com/flopwire/flopwire/commit/85cd1ec668ce3a30d5948129430b94c12c371760))
* trim agent guidance using native argument schemas ([#327](https://github.com/flopwire/flopwire/issues/327)) ([ad1d09e](https://github.com/flopwire/flopwire/commit/ad1d09e0fe37945f94d8d6d8333a581c24ea6793))

## 0.1.0 (2026-10-10)


### Scope and deferred checks

This release provides the CLI, collector, server, MCP tools, harness plugins,
admin console, and deployment files as source. GitHub provides source archives;
no built binaries or container images are published, and no deployment is upgraded.
See the [archive build instructions](https://github.com/flopwire/flopwire/blob/main/docs/releases.md#release-assets)
and [measured qualification record](https://github.com/flopwire/flopwire/blob/main/notes/log/release-readiness-v0.1.0-2026-10-10.md).

This source release includes the completed owner-selected collection, folder-policy, coverage,
and bounded two-worker work. Selected core messaging checks passed on the installed
TUI, IDE and Claude Desktop Local Code surfaces. Remaining manual acceptance
checks are deferred in [#58](https://github.com/flopwire/flopwire/issues/58),
[#59](https://github.com/flopwire/flopwire/issues/59), and
[#60](https://github.com/flopwire/flopwire/issues/60).

The Codex IDE missed-prompt case remains unresolved and deferred until
recurrence ([#228](https://github.com/flopwire/flopwire/issues/228)). Broad
hardening remains deferred ([#150](https://github.com/flopwire/flopwire/issues/150)).
These entries describe shipped changes, not completion of those open issues.

Long-running MCP retrieval follows saved credentials after device rotation.
The client fix also bounds configuration-lock waiting and checks error details
against the credential actually sent. PR #233 passed independent review,
credential-lifecycle tests, Docker E2E, CI, and a source-archive build.


### Features

* **agent:** ended sessions leave presence; the instruction is leased ([#67](https://github.com/flopwire/flopwire/issues/67), [#82](https://github.com/flopwire/flopwire/issues/82), [#101](https://github.com/flopwire/flopwire/issues/101)) ([1887a77](https://github.com/flopwire/flopwire/commit/1887a77cce413ed4dd715aba5517e93c2f660541))
* **agent:** find delivered messages in hook context as the index parses ([8efa62b](https://github.com/flopwire/flopwire/commit/8efa62bfeebfed60e08af8b35a9109e6e435f8ce))
* **agent:** index and sync opencode sessions ([ee3dbc4](https://github.com/flopwire/flopwire/commit/ee3dbc4198df1d7b9554ac0a162b28f9c86bc6d0)), closes [#62](https://github.com/flopwire/flopwire/issues/62)
* **agent:** name the credential source in setup --check and agent status ([c3beb2d](https://github.com/flopwire/flopwire/commit/c3beb2d327c94c90d4f9e0cc6e555dadaded7483)), closes [#71](https://github.com/flopwire/flopwire/issues/71)
* **agent:** opencode presence from the plugin's registry ([94f1e4a](https://github.com/flopwire/flopwire/commit/94f1e4a99c6c72214013c3e8a8b5de30d2769ad7)), closes [#62](https://github.com/flopwire/flopwire/issues/62)
* **agent:** preserve sync provenance and committed export delivery ([dd804a5](https://github.com/flopwire/flopwire/commit/dd804a59a1efd01ef8c353fa54853aed71a7ac2d))
* **bus:** 7-day retention for bus rows, coalesced refusals ([#70](https://github.com/flopwire/flopwire/issues/70)) ([ceec7a0](https://github.com/flopwire/flopwire/commit/ceec7a03efd797401d616fdd3ced30a646980cb0))
* **bus:** coalesce repeated refusals into one row per session, code and hour ([251e09e](https://github.com/flopwire/flopwire/commit/251e09ed2ff405dfe9cab9095ce0049efa8ab807)), closes [#70](https://github.com/flopwire/flopwire/issues/70)
* **bus:** delete final messages and their audit rows after a 7-day retention ([4942a0a](https://github.com/flopwire/flopwire/commit/4942a0a51343aec53466cc0929afa869d0cad19c)), closes [#70](https://github.com/flopwire/flopwire/issues/70)
* **bus:** mark a delivered message read from the device's read receipt ([5df0aa8](https://github.com/flopwire/flopwire/commit/5df0aa8c46ddc2614027778c5be861a74f7e93d0))
* **bus:** push delivery into Claude cloud and Devin cloud sessions ([cc808c9](https://github.com/flopwire/flopwire/commit/cc808c91823ea580a0e1b47811d6ace0e7624d00))
* **bus:** read receipts from the recipient's transcript ([#65](https://github.com/flopwire/flopwire/issues/65)) ([abd2f76](https://github.com/flopwire/flopwire/commit/abd2f7628720ce2b4a0c26b7625b4f753ae1ffb1))
* **busrender:** cloud instruction and push rendering ([a8aabfa](https://github.com/flopwire/flopwire/commit/a8aabfa99bc599a39c5169ada8b5e52098b9e257))
* **bus:** session ended, ended sessions leave peers, leased standing instruction, deterministic ack test ([#67](https://github.com/flopwire/flopwire/issues/67), [#82](https://github.com/flopwire/flopwire/issues/82), [#101](https://github.com/flopwire/flopwire/issues/101), [#104](https://github.com/flopwire/flopwire/issues/104)) ([52c823a](https://github.com/flopwire/flopwire/commit/52c823a2007bd0bc8f6da34f403c391d8dc1f317))
* **bus:** undelivered with reason session_ended on the device's report ([#67](https://github.com/flopwire/flopwire/issues/67)) ([afab46f](https://github.com/flopwire/flopwire/commit/afab46f84384758e570a05d1505e986a1a27ef51))
* **bus:** user-owned cloud sessions, their claim, and push_failed ([48c2387](https://github.com/flopwire/flopwire/commit/48c2387cd1dc56d64ba81e601cfb28aa43b3133c))
* **cli:** cloud sessions in peers, receipts and agent status ([d2c2904](https://github.com/flopwire/flopwire/commit/d2c29042603d72531ef4d1fd2a97a6849ab7478d))
* default enrolled retrieval to the shared server ([d069360](https://github.com/flopwire/flopwire/commit/d0693600f6b90793dfa526a6095d119ea2630ed8))
* default enrolled retrieval to the shared server ([c11e920](https://github.com/flopwire/flopwire/commit/c11e920ae98f20d3dc6e4ffa60d31461047eb672))
* **devicebus:** ended sessions and a leased standing instruction ([#67](https://github.com/flopwire/flopwire/issues/67), [#82](https://github.com/flopwire/flopwire/issues/82), [#101](https://github.com/flopwire/flopwire/issues/101)) ([cd1a8c0](https://github.com/flopwire/flopwire/commit/cd1a8c01cb78f161429ef5d6df330a7b7eaffabf))
* **devicebus:** list cloud sessions and push messages while they run ([fab0524](https://github.com/flopwire/flopwire/commit/fab0524b634c05228b51c3c8f895ef06d981b494))
* **devicebus:** record read sightings and send read receipts ([f441272](https://github.com/flopwire/flopwire/commit/f44127277c0acbd3d4d583b9ad782fc833548d23))
* **devicesync:** require durable proofs for protected source capture ([#185](https://github.com/flopwire/flopwire/issues/185)) ([f29f935](https://github.com/flopwire/flopwire/commit/f29f935375adf7c4728aecbf2859d59feb680f82))
* **devin:** tell whether a subagent's nodes hold a string ([ade3796](https://github.com/flopwire/flopwire/commit/ade379631a26f9c87e48afc7fe74d9da1b61a59f))
* **hook:** SessionEnd ends the session; the instruction is confirmed ([#67](https://github.com/flopwire/flopwire/issues/67), [#82](https://github.com/flopwire/flopwire/issues/82), [#101](https://github.com/flopwire/flopwire/issues/101)) ([8542cab](https://github.com/flopwire/flopwire/commit/8542cabea8627ed7c8ccc4eeeb9ca7423cb55555))
* **hook:** the opencode plugin's delivery, confirm and hello events ([e03a787](https://github.com/flopwire/flopwire/commit/e03a78755e42098cb9a11fddc1ba5e4050cf90a6)), closes [#62](https://github.com/flopwire/flopwire/issues/62)
* **import:** recover CASS-only history with explicit provenance ([70ec399](https://github.com/flopwire/flopwire/commit/70ec39991c3aa3d16fc8e12466e5471bb523d228))
* **import:** recover selected CASS history with explicit provenance ([81624d8](https://github.com/flopwire/flopwire/commit/81624d8b1e30400701f79a35b5f21c52f198ed88))
* **inbox:** show when a read message was read ([9fe13d3](https://github.com/flopwire/flopwire/commit/9fe13d37310ce5cb913f7fc944a3423bce2e39fe))
* match a repository across devices by its uploaded remote ([#102](https://github.com/flopwire/flopwire/issues/102)) ([3fbadc4](https://github.com/flopwire/flopwire/commit/3fbadc4c86b9f8de6399efdd4faa24b515cf10d6))
* opencode plugin, setup and probe ([2603cb6](https://github.com/flopwire/flopwire/commit/2603cb62f65cb04bd453d587c6a7d828341c71a1))
* parse and index opencode sessions ([b08fa48](https://github.com/flopwire/flopwire/commit/b08fa4883980ccf296c3e4b0cb2854ebb74ab194))
* **plugins:** hooks find flopwire through a shim and a recorded binary path ([e4ea25e](https://github.com/flopwire/flopwire/commit/e4ea25effccc27a01d7e71aa346e9b7697272a2c))
* **plugins:** hooks find flopwire through a shim and a recorded path ([6a72fae](https://github.com/flopwire/flopwire/commit/6a72faeab4366e81bd2f4309c2d86f27359a3567))
* **plugins:** run flopwire hook on SessionEnd ([#67](https://github.com/flopwire/flopwire/issues/67), [#82](https://github.com/flopwire/flopwire/issues/82)) ([434b1ce](https://github.com/flopwire/flopwire/commit/434b1ce74581a0b7d2f3375c123e608c0ade5cbc))
* **plugin:** the Flopwire plugin for opencode ([c8671ed](https://github.com/flopwire/flopwire/commit/c8671ed2e5790fd84f8088a291b8161fdea28f4c)), closes [#62](https://github.com/flopwire/flopwire/issues/62)
* **probe:** --as-installed runs the plugins' own hook commands ([e87add2](https://github.com/flopwire/flopwire/commit/e87add2d853cac205ceba660e471c536efcd1a7b))
* **probe:** flopwire probe re-runs the delivery marker tests ([ace3dc8](https://github.com/flopwire/flopwire/commit/ace3dc8042d06f7d9ac3c14ad3619b47ef2946d8))
* **probe:** flopwire probe re-runs the delivery marker tests ([447a8b6](https://github.com/flopwire/flopwire/commit/447a8b6f9c030a0bf5c347c4d85450af2fec0f2c)), closes [#69](https://github.com/flopwire/flopwire/issues/69)
* **probe:** opencode as a fourth harness ([9cb087d](https://github.com/flopwire/flopwire/commit/9cb087d6cbc948e6b65768ffb1691127b37a2f6d)), closes [#62](https://github.com/flopwire/flopwire/issues/62)
* **retrieval,bus:** match a repository across devices by its remote ([301fe7e](https://github.com/flopwire/flopwire/commit/301fe7e07dd2ea201c1358aeb4ce6f9856280d08))
* **setup:** compare the Claude Code plugin with the flopwire binary ([a19bdb2](https://github.com/flopwire/flopwire/commit/a19bdb280fa495e9e403ff924fc75a035403f132)), refs [#58](https://github.com/flopwire/flopwire/issues/58)
* **setup:** install the opencode plugin ([a73f019](https://github.com/flopwire/flopwire/commit/a73f019ce6ace31103d2a7768457488aaeda0475)), closes [#62](https://github.com/flopwire/flopwire/issues/62)
* **setup:** report hooks a Devin plugin update enabled ([44f121f](https://github.com/flopwire/flopwire/commit/44f121f83cb8ec67300b813d2fe5d83e2c8ab077)), refs [#60](https://github.com/flopwire/flopwire/issues/60)
* **setup:** report the local index state ([1d0552d](https://github.com/flopwire/flopwire/commit/1d0552d7644728d41a8280a06a150568756049f9)), refs [#58](https://github.com/flopwire/flopwire/issues/58)
* **sync:** add authenticated policy metadata client ([1f7581d](https://github.com/flopwire/flopwire/commit/1f7581d7fb4e8605005afee7f160014d4daff0cf))
* **sync:** allow compact restriction requests for scope limits ([#184](https://github.com/flopwire/flopwire/issues/184)) ([c930b9e](https://github.com/flopwire/flopwire/commit/c930b9e8a835b5d4c1367a674af01c5b7f92f558))
* **sync:** bind metadata policy requests to reported device directories ([38c8216](https://github.com/flopwire/flopwire/commit/38c82161c26c6994d1819ea339ca4c97d330d340))
* **sync:** define acknowledged host policy wire contract ([e55729d](https://github.com/flopwire/flopwire/commit/e55729d9ea06dce936eec4877cd74166292008bd))
* **sync:** define acknowledged host policy wire contract ([9715b33](https://github.com/flopwire/flopwire/commit/9715b3350bbbc8db5bdba40ebd26a510c27219a8))
* **sync:** identify recovered copies for restriction-only reconciliation ([#183](https://github.com/flopwire/flopwire/issues/183)) ([71af81b](https://github.com/flopwire/flopwire/commit/71af81b47994bd25132f5a69323823522da94cd3))
* **sync:** upload each session's main checkout and remote ([e2bbd18](https://github.com/flopwire/flopwire/commit/e2bbd18319f8740ed5774b05dbe283ee974e2f9c))
* **transcript:** a message the opencode plugin delivered is hook context ([c36bc4f](https://github.com/flopwire/flopwire/commit/c36bc4f1d2978cb92950f26f582779a34b5bf5c2)), closes [#62](https://github.com/flopwire/flopwire/issues/62)
* **transcript:** parse the opencode session store ([5200790](https://github.com/flopwire/flopwire/commit/5200790fccf7bd4742816e1fde1ef46c1a531d1f)), closes [#62](https://github.com/flopwire/flopwire/issues/62)
* **vendorcloud:** Claude cloud and Devin cloud adapters ([155d777](https://github.com/flopwire/flopwire/commit/155d77719eadcf1ae86c438f90513b2659650c97))


### Bug Fixes

* **agent:** a deleted working directory does not take an ancestor's repository ([b544e26](https://github.com/flopwire/flopwire/commit/b544e265ca52b44a9ff34bcb40f261fbba148141))
* **agent:** a new Codex subagent thread resolves to its parent ([adf953e](https://github.com/flopwire/flopwire/commit/adf953e0e5b150f1d00c37272d46697a9524aecf)), closes [#71](https://github.com/flopwire/flopwire/issues/71)
* **agent:** a slow or failing lsof leaves Devin locks held ([19cccf3](https://github.com/flopwire/flopwire/commit/19cccf3f01db5bcfe1a2f46f0041f9c25d4d6835))
* **agent:** an [@user](https://github.com/user) repo never resolves to a remote the path rules withhold ([a28f019](https://github.com/flopwire/flopwire/commit/a28f019efdc2b361a75cec7ddf80dfa65de0a3f9))
* **agent:** an opencode TUI's sessions stay live when its plugin worker starts late ([5bfa4c8](https://github.com/flopwire/flopwire/commit/5bfa4c83d37aabe0741cf4ce0ef1e965a5a7c4ee))
* **agent:** avoid repeated Cowork enforcement while retaining failed purges ([c60d75a](https://github.com/flopwire/flopwire/commit/c60d75abc8527f9df07852a6bf24048479467494))
* **agent:** bound Cowork passes without expiring local preparation ([7a18947](https://github.com/flopwire/flopwire/commit/7a18947b231938fbf9582917f12cb8820ef584e2))
* **agent:** connect to the server after a first login without a restart ([f27d685](https://github.com/flopwire/flopwire/commit/f27d68552e60fa903485015edd19e87f78cd2bfa)), closes [#71](https://github.com/flopwire/flopwire/issues/71)
* **agent:** credential source visibility; bus starts on first login ([5f21ed8](https://github.com/flopwire/flopwire/commit/5f21ed8f060bab31a2e63cba0728eaf9d62446cc))
* **agent:** Devin liveness per session and interrupted turns idle ([a97f962](https://github.com/flopwire/flopwire/commit/a97f9627e7b22862b37225f2d10858af437a6bb2))
* **agent:** Devin liveness per session, and an interrupted turn reads idle ([2194478](https://github.com/flopwire/flopwire/commit/219447855e94f2ab7e7e87978a55d1159787abe5))
* **agent:** keep status responsive during capture and diagnostic waits ([b41fd10](https://github.com/flopwire/flopwire/commit/b41fd10fabd815c8d44a86a97f40d8896823432b))
* **agent:** match a withheld repo name as --repo expansion does ([5942c93](https://github.com/flopwire/flopwire/commit/5942c93c5aba125b8aad233a1a05ad9f199370f5))
* **agent:** redact a presence title before the 100-rune cut ([6449051](https://github.com/flopwire/flopwire/commit/6449051b27d783794ccc75b889f639b34b168a53)), closes [#71](https://github.com/flopwire/flopwire/issues/71)
* **agent:** refuse a ref that carries a withheld session id in any form ([de014db](https://github.com/flopwire/flopwire/commit/de014dba63aea02c6001ce10ea881dffc6f8372d))
* **agent:** remove an opencode registry file whose pid is dead ([70c2cec](https://github.com/flopwire/flopwire/commit/70c2cec5fbb8802d0651cf1e466e6fec8b552a8a))
* **agent:** retry a bus call refused by the agent's own rotation ([ab38eef](https://github.com/flopwire/flopwire/commit/ab38eef854022d0ea536466fa1f5ceeea41cab80))
* **agent:** retry a bus call refused by the agent's own rotation ([#110](https://github.com/flopwire/flopwire/issues/110)) ([00847e7](https://github.com/flopwire/flopwire/commit/00847e7d6a004c799803a59940eda44339f975f2))
* **agent:** say when this shell's credential is not the running agent's ([9a767aa](https://github.com/flopwire/flopwire/commit/9a767aaad3600143b0df3d4bf5c67152a2b79632))
* **agent:** start Cowork RPC timeout after local preparation ([8d4b970](https://github.com/flopwire/flopwire/commit/8d4b970f081d9b7774660aedfe1f7d8be0c14682))
* **agent:** status no longer queues on the index writer; setup --check uses ping ([8bf752e](https://github.com/flopwire/flopwire/commit/8bf752ecf878be7161dd0f8342c5deb8558d82b9))
* **agent:** stop a status scan when its client hangs up ([203dbca](https://github.com/flopwire/flopwire/commit/203dbca547054736d8471ddb8f5556c6a88ca550))
* **agent:** take no read from a transcript the path rules deny ([688fe82](https://github.com/flopwire/flopwire/commit/688fe82ae8806452a76ea631952ab7f00546b4b4))
* **agent:** wait out a short-lived index lock before reporting another agent ([bbcea39](https://github.com/flopwire/flopwire/commit/bbcea39154d26a80aad5a7db594176a634329016))
* **bench:** bound stderr drain after idle child exits ([642dae8](https://github.com/flopwire/flopwire/commit/642dae8500b43d077a65b95256e9326b05bd09e3))
* **bench:** fail on unexpected idle agent exits ([eced3cc](https://github.com/flopwire/flopwire/commit/eced3ccca0b4e5ccb452713a557f4d3bdfe1caa4))
* **bench:** isolate vendor credentials and classify compatibility smoke ([5f7ba25](https://github.com/flopwire/flopwire/commit/5f7ba257fc5ad457c56b99ce56d9e5116c742a5e))
* **bench:** isolate vendor credentials and classify compatibility smoke ([91068e3](https://github.com/flopwire/flopwire/commit/91068e3ad4cbfd5e9b47d38c8d07685bd482c1b8))
* **bench:** reject unexpected idle agent exits ([86e9261](https://github.com/flopwire/flopwire/commit/86e92619257a3ee5070b15d2d91633c029eb6a1e))
* **bench:** run the pinned baseline without unsupported flags ([05ffbbe](https://github.com/flopwire/flopwire/commit/05ffbbe4e0860d004fe8e2d004418ec762654cf0))
* **bench:** support the historical baseline without opencode flags ([37bd482](https://github.com/flopwire/flopwire/commit/37bd48201c6c02cd033666467313d4e082a36c61))
* **bench:** synchronize live stderr snapshots ([f600d97](https://github.com/flopwire/flopwire/commit/f600d97108f5fda855f94fa8fc5cc9d6e1127fe0))
* **bench:** synchronize live stderr snapshots ([b08eaaf](https://github.com/flopwire/flopwire/commit/b08eaaf22486784a9da546fb9d4d62fb90e8d8c5))
* bound ingest batches by retained text bytes ([e4f482e](https://github.com/flopwire/flopwire/commit/e4f482e8f467e14e7fef3cab61ebcc9ef7287a1d))
* bound ingest batches by retained text bytes ([6e037b8](https://github.com/flopwire/flopwire/commit/6e037b82ef5080c7c00bc9cee73e82deab1af132))
* **bus:** a new session is waited for, not refused, on its first send ([765aecb](https://github.com/flopwire/flopwire/commit/765aecbdb631e712d7b9a652467e285b61394759)), closes [#71](https://github.com/flopwire/flopwire/issues/71)
* **bus:** a ref with a newline cannot pass for a header ([f3a6ac6](https://github.com/flopwire/flopwire/commit/f3a6ac63f86a41a845404c87a12ae5f08926af01)), closes [#71](https://github.com/flopwire/flopwire/issues/71)
* **bus:** a refusal by a send ceiling does not count toward the ceilings ([4ef48eb](https://github.com/flopwire/flopwire/commit/4ef48ebf890fb1b2a926bdf3ec9ad7b1ee2409a1))
* **bus:** a withheld recipient's refusal does not suggest the same recipient ([bf49bc8](https://github.com/flopwire/flopwire/commit/bf49bc842b2f7ce14e57fb890a7ee411da2f2216)), closes [#71](https://github.com/flopwire/flopwire/issues/71)
* **bus:** answer a waiting poll at once when the server shuts down ([b6fa2d9](https://github.com/flopwire/flopwire/commit/b6fa2d938b208c22fc159b780899d0dfdc20cde1)), closes [#70](https://github.com/flopwire/flopwire/issues/70)
* **bus:** coalesce a refusal only with one to the same recipient and thread ([f4a52d2](https://github.com/flopwire/flopwire/commit/f4a52d2b59e0bcaa4ca95318b7a5e2851959f17d))
* **bus:** count refused sends toward the hourly send ceilings ([e6d6d63](https://github.com/flopwire/flopwire/commit/e6d6d63923235ab5abd99b4d43b603913eea7561)), closes [#70](https://github.com/flopwire/flopwire/issues/70)
* **bus:** device-side hardening from [#71](https://github.com/flopwire/flopwire/issues/71) (withheld refs, title cut, Codex _meta, control chars) ([23647b9](https://github.com/flopwire/flopwire/commit/23647b9ea07607910a1a1b25ebe47436097f775e))
* **bus:** drop control characters from a send's body and refs ([78a99c1](https://github.com/flopwire/flopwire/commit/78a99c1dfd5d6f513e2bf40494e46b8e20ee3320)), closes [#71](https://github.com/flopwire/flopwire/issues/71)
* **bus:** hooks inside subagents take nothing; a subagent sends as its session ([29ce2cc](https://github.com/flopwire/flopwire/commit/29ce2cc69c266d4bba6076dba5760a6221ef8341))
* **bus:** keep an inbox thread of empty lines within the MCP budget ([905f4ee](https://github.com/flopwire/flopwire/commit/905f4ee7974f4f0f503305570d2b03abd28acf6c))
* **bus:** keep the session-ended checks per-message index probes ([fefdd0c](https://github.com/flopwire/flopwire/commit/fefdd0cdf4b0aaa51bb70201b65c49b51b9984a7))
* **bus:** new-session sends, one-line refs, local-only ceilings ([9701f31](https://github.com/flopwire/flopwire/commit/9701f3113afb2391eb2c88cc2eaeb743f657bf49))
* **bus:** no polling without a device credential ([8485268](https://github.com/flopwire/flopwire/commit/8485268b159029a43ea80033c320e0d2f7a07404)), closes [#71](https://github.com/flopwire/flopwire/issues/71)
* **bus:** preserve idle presence and deliver durable failure notices ([42b2833](https://github.com/flopwire/flopwire/commit/42b2833b528b7a6da100895f173e4243b5aa11ac))
* **bus:** reach a session without a remote, refuse an ambiguous repo name ([4493d91](https://github.com/flopwire/flopwire/commit/4493d91bc1cff53124a702b5111e2612103ab840))
* **bus:** recover status leases after clock rollback ([73968ec](https://github.com/flopwire/flopwire/commit/73968ec0adfc5e85191ef86b2d187985227636f1))
* **bus:** refuse a send whose refs or recipient name a withheld session ([b200ce2](https://github.com/flopwire/flopwire/commit/b200ce2bb57fabcc497168efce1c78a8211c2849)), closes [#71](https://github.com/flopwire/flopwire/issues/71)
* **bus:** refuse an [@user](https://github.com/user) repo or peers filter the path rules withhold ([682b3c8](https://github.com/flopwire/flopwire/commit/682b3c833a792fc0c82d04b82614a4a010d46d81)), closes [#71](https://github.com/flopwire/flopwire/issues/71)
* **bus:** refused sends use send quota, polls answer on shutdown, stricter index guard ([6fb0f3c](https://github.com/flopwire/flopwire/commit/6fb0f3c0ead71290abd48e1ffc20ba904d689e2a))
* **bus:** report a plain EACCES on the agent socket as permission_denied ([32f60ac](https://github.com/flopwire/flopwire/commit/32f60ac025404813b0b243ed9c27188a6ba5be7d)), refs [#59](https://github.com/flopwire/flopwire/issues/59)
* **bus:** retain confirmed idle sessions and report failed deliveries ([6088c16](https://github.com/flopwire/flopwire/commit/6088c16234d57fadddd233a32fa1dd1316b95143))
* **bus:** rotate unprinted delivery notices fairly ([a77cfc1](https://github.com/flopwire/flopwire/commit/a77cfc1556c00df90897508b69161e019ead3084))
* **bus:** send from a subagent as its session ([390e179](https://github.com/flopwire/flopwire/commit/390e179aad4374d8fe46b4bf77f2bb5a2b0ac93f))
* Claude Code plugin follow-ups from [#58](https://github.com/flopwire/flopwire/issues/58) (empty index, version check, duplicate MCP entries) ([265c5f6](https://github.com/flopwire/flopwire/commit/265c5f633fa14e35f5f422a1c42b6fc8968f9520))
* **cli:** a reply whose parent retention deleted is still is_reply ([5dc4cbf](https://github.com/flopwire/flopwire/commit/5dc4cbfb2d4d350ad12ea0c4feda04186075c990))
* **cli:** keep the grep help within 100 columns with opencode in it ([cdbe2ba](https://github.com/flopwire/flopwire/commit/cdbe2ba0a9172db2edf3bf5d018194763bfb53ba)), closes [#62](https://github.com/flopwire/flopwire/issues/62)
* **cli:** only setup replaces a recorded binary that still exists ([bdfbb26](https://github.com/flopwire/flopwire/commit/bdfbb26afe91b9886a1c4e021887598558ca3e63))
* **cmd:** help for accept, accepts and revoke; usage names every setup harness and the accept password ([d5f6345](https://github.com/flopwire/flopwire/commit/d5f6345b180f55f36632d72b8baebc71cc4b4658))
* **codex:** a rollout lookup takes the whole thread id ([e86b517](https://github.com/flopwire/flopwire/commit/e86b5176381de9e717dead85c77b296c474f0139))
* **codex:** async Stop hook, sandbox_blocked only in a sandbox, verified sandbox docs ([6457473](https://github.com/flopwire/flopwire/commit/64574736bf92951dd42ac8e23bb255d76287caff))
* **deploy:** give the server 15 s to stop under Docker Compose ([0f7b430](https://github.com/flopwire/flopwire/commit/0f7b430c8e2c12a76300c8563e95ab0912b38085)), closes [#70](https://github.com/flopwire/flopwire/issues/70)
* **deploy:** restart database and object storage after host reboot ([792980d](https://github.com/flopwire/flopwire/commit/792980d1e1cbf71ff49ffc695ec50982fd817025))
* **deploy:** restart database and object storage with the server ([27cbb85](https://github.com/flopwire/flopwire/commit/27cbb852646a1928b56ac03f775d58d3fb07141b))
* **devicebus:** a busy or idle flip keeps the poll cursor ([029cf8d](https://github.com/flopwire/flopwire/commit/029cf8ddb3ef4d4aeff641d0d7c6511ccf44ad80)), closes [#71](https://github.com/flopwire/flopwire/issues/71)
* **devicebus:** a local send waits for presence to list a new sender ([b471d46](https://github.com/flopwire/flopwire/commit/b471d46e244302e40991420bb89ac3c1693f5de6))
* **devicebus:** a login racing the no-device check resumes the bus ([fecc700](https://github.com/flopwire/flopwire/commit/fecc7008d0913621504a2ed3b96bdf196e41bd94))
* **devicebus:** a session the registry showed gone resumes with any later holder ([97cc676](https://github.com/flopwire/flopwire/commit/97cc676123e262e4f913211c2f48e157966b74c1))
* **devicebus:** a slow poll answer does not shift the learned clock skew ([ee0dbd8](https://github.com/flopwire/flopwire/commit/ee0dbd8a13304f941a3ecb2f23836efefde3c608))
* **devicebus:** ask the vendor whether the turn still runs before a cloud push ([60aeee9](https://github.com/flopwire/flopwire/commit/60aeee919471f3c9ef5da297fa9fd441bb3f84e5))
* **devicebus:** bound the repolls of a refused send and of a hook's nudge ([87ef70c](https://github.com/flopwire/flopwire/commit/87ef70c3c04a4eac205635e631f431bd39313f0c))
* **devicebus:** judge a server message's expiry by the server's clock ([94c7f1b](https://github.com/flopwire/flopwire/commit/94c7f1b8617d06587da74a6278a82beeddcb2575)), closes [#71](https://github.com/flopwire/flopwire/issues/71)
* **devicebus:** local-only sends keep the server's device ceiling and pending count ([6ca4fdc](https://github.com/flopwire/flopwire/commit/6ca4fdc8d19098477011630cb8f0b2914a6b27b5)), closes [#71](https://github.com/flopwire/flopwire/issues/71)
* **devicebus:** owe no read receipt for a rejected delivery ([311058c](https://github.com/flopwire/flopwire/commit/311058c3702fb359fe288bc1ec9ba41e7fb1e15c))
* **devicebus:** receipts refused for the credential wait for a new one ([c4ebfc9](https://github.com/flopwire/flopwire/commit/c4ebfc912405bbd051fe6f4f7fb04a9110502cd0)), closes [#71](https://github.com/flopwire/flopwire/issues/71)
* **devicebus:** server-clock expiry, parked receipts, no polling without a device credential ([8c259bd](https://github.com/flopwire/flopwire/commit/8c259bd0ecfec9a914de340a48466ee8262f7804))
* **devicebus:** the withheld check sees a ref's tab as written ([992d18a](https://github.com/flopwire/flopwire/commit/992d18ac338a6a2bd6b3dad1d8bd8477b03db882))
* **devicebus:** without a server, the session_ended mark matches the receipt ([22386a4](https://github.com/flopwire/flopwire/commit/22386a457b2301a60f3d757af979cdc1efe29f5f))
* **devicesync:** cancel optional status redaction queries ([0a89604](https://github.com/flopwire/flopwire/commit/0a8960492567d756e6cd50d5066048dc8112a661))
* **devicesync:** own serial spool reference transitions ([4ab97c7](https://github.com/flopwire/flopwire/commit/4ab97c72230441fef0cbe1fa4cf0dc62ae0a2f89))
* **devicesync:** qualify empty native generations before capture ([#191](https://github.com/flopwire/flopwire/issues/191)) ([99a5673](https://github.com/flopwire/flopwire/commit/99a5673b7427ff64b1781cc5e7975332b3dd1ed4))
* **devicesync:** require matching collector origin for capture evidence ([#189](https://github.com/flopwire/flopwire/issues/189)) ([60be06c](https://github.com/flopwire/flopwire/commit/60be06c44bcd2060bfd06474dcdda8bfd30e7ed8))
* **devicesync:** retain committed tails through capture publication ([#217](https://github.com/flopwire/flopwire/issues/217)) ([86cd812](https://github.com/flopwire/flopwire/commit/86cd8127896f2ee647b48752997f7602323966af))
* **devicesync:** use an export append only on a line boundary ([2fa6a25](https://github.com/flopwire/flopwire/commit/2fa6a25cc56cb6b21c618197afbf875fb768bd61))
* **devin:** a background subagent's tool call is not the session's own ([c2ab697](https://github.com/flopwire/flopwire/commit/c2ab69752d2f1f1a87f9a14f206aab70f54e6f5f))
* **devin:** bound the store poller's work to what changed ([91455d6](https://github.com/flopwire/flopwire/commit/91455d68ec24c4a0d8806ea31618303505aa3225))
* **devin:** keep live session graphs across polls ([186ba05](https://github.com/flopwire/flopwire/commit/186ba058aa6165fb8aca3c3155fed2665ef74ead))
* **devin:** read a main chain switch by row id ([e78c427](https://github.com/flopwire/flopwire/commit/e78c42753240aa1694b5c6f6ebc0998b419fe0bf))
* **devin:** read interrupt markers and stored sessions; a forked run_subagent call is abandoned ([e7666d6](https://github.com/flopwire/flopwire/commit/e7666d6c24da94173af27589d71dd71f017afdd1))
* follow device credential rotations in MCP retrieval ([f74ee40](https://github.com/flopwire/flopwire/commit/f74ee40cee4c9559e1491024ea030e3b8dd56e11))
* **grep:** bound literal expansion work for long patterns ([30a7625](https://github.com/flopwire/flopwire/commit/30a76254836933568afb6909e9a9c758ebf87904))
* **grep:** narrow literal regex alternatives with whole substrings ([50cc3b6](https://github.com/flopwire/flopwire/commit/50cc3b6030c042163e0534521f4d0ca994d0f8c6))
* **grep:** use full literal regex alternatives for candidates ([5f51345](https://github.com/flopwire/flopwire/commit/5f513459cd242b8829a16d5066c891f1373766f0))
* **hook:** a second Claude process's SessionEnd does not end the session ([74aa329](https://github.com/flopwire/flopwire/commit/74aa329b040c7b628b09dabb548c1471667fec30))
* **hook:** a session under a subagents/ directory is not a subagent ([62285aa](https://github.com/flopwire/flopwire/commit/62285aad57bcac826d6329f2b307c137faab3e86))
* **hook:** say why a Devin tool hook delivered nothing when the store is unreadable ([a5d879d](https://github.com/flopwire/flopwire/commit/a5d879d20b19b1eeb359f6ceac90a6c355239eb9))
* **hook:** take nothing for the parent inside a subagent ([c8ec47b](https://github.com/flopwire/flopwire/commit/c8ec47be18f6634328c22e9b8747b5cc778b4678))
* **ingest:** advance conversation activity from message timestamps ([09c2bc4](https://github.com/flopwire/flopwire/commit/09c2bc433db85ab0a98682c70613cd1a7d1cc3b2))
* **ingest:** bound stored policy sweep pages ([#192](https://github.com/flopwire/flopwire/issues/192)) ([2b4fcfd](https://github.com/flopwire/flopwire/commit/2b4fcfd9e1f2e0674f4d21971bcf038071cc9c1f))
* **ingest:** keep session activity current with message timestamps ([6f80dd1](https://github.com/flopwire/flopwire/commit/6f80dd18e4e5071d963484b8f54e95e9cc69ff7c))
* **ingest:** preserve literal NUL escapes in enrichment JSON ([c7d1727](https://github.com/flopwire/flopwire/commit/c7d1727cf23861f26628160079b591e1b6a5787c))
* **ingest:** preserve literal NUL escapes in enrichment JSON ([f434392](https://github.com/flopwire/flopwire/commit/f4343923b41eb6dcb27fef5e5b7ba37cff800c02))
* **ingest:** reserve exact device paths during flush ([65a0518](https://github.com/flopwire/flopwire/commit/65a051813554ff1a4ebbf06d286cca0b2caec446))
* integrate shared search with repository identity and opencode ([a58b500](https://github.com/flopwire/flopwire/commit/a58b5000a110788e63e32faa3e59dbba2fe97b66))
* **localindex:** bind a repo filter's roots as one JSON array, capped ([748686d](https://github.com/flopwire/flopwire/commit/748686dc667df9dff4b4708e2d139bd8c652a9e8))
* **localindex:** read the extraction summary from one snapshot ([923208b](https://github.com/flopwire/flopwire/commit/923208b42b9dcea9952b406fc3d342d77dedd4af))
* **localindex:** read the extraction summary on the read pool, not the writer ([0ede2d0](https://github.com/flopwire/flopwire/commit/0ede2d088d41d270259fb22bc71ae0bd04fc95e1))
* **localindex:** run one extraction summary scan at a time ([b40e04c](https://github.com/flopwire/flopwire/commit/b40e04cd3f7fea37d6ed67963876257117675890))
* **mcp:** look at the process name before a Claude session file in UnderCodex ([b7e7e0a](https://github.com/flopwire/flopwire/commit/b7e7e0ad193b4cc8ca5e56bc5ff64ad9c0cdef00)), closes [#71](https://github.com/flopwire/flopwire/issues/71)
* **mcp:** serve an empty index on a device whose agent never ran ([94c9e42](https://github.com/flopwire/flopwire/commit/94c9e4273d47fa4105a07ce5fba053954f374c90)), refs [#58](https://github.com/flopwire/flopwire/issues/58)
* **mcp:** serve when the local index exists but does not open yet ([1f87164](https://github.com/flopwire/flopwire/commit/1f871643b9198f870d3bf02c56802927fbe08970))
* **mcp:** trust _meta's Codex thread id only when Codex launched the server ([fa4e015](https://github.com/flopwire/flopwire/commit/fa4e01504b978227d35a4814f0bc27274f0a6b4d)), closes [#71](https://github.com/flopwire/flopwire/issues/71)
* **opencode:** a delivered part counts only when its wrapper names the metadata's id ([38b53ce](https://github.com/flopwire/flopwire/commit/38b53ce3510d7f539a5d0efebdea90432c1181b0)), closes [#62](https://github.com/flopwire/flopwire/issues/62)
* **opencode:** carry a subagent's depth in its export ([2a4fd29](https://github.com/flopwire/flopwire/commit/2a4fd297e10846f77d28455fc1492902f02713ed))
* **opencode:** confirm a promptAsync delivery only when opencode stores its part ([a4ccf61](https://github.com/flopwire/flopwire/commit/a4ccf617613374cb71c3ad9586e93631d5b11972))
* **opencode:** emit a row that appears below the saved highest id ([3bc8dbc](https://github.com/flopwire/flopwire/commit/3bc8dbc93614af466d00cde8b96716a2688cff8d))
* **perfguard:** require a condition on the named index's leading column ([50634ed](https://github.com/flopwire/flopwire/commit/50634edf2b2535c0cc968a798895f0f60d1604bc))
* **plugin:** a Claude Code hook that fails says so instead of exiting 0 ([51fcc7f](https://github.com/flopwire/flopwire/commit/51fcc7f91c7be607c3f27ea76f4c5cb55b8d9db3)), refs [#58](https://github.com/flopwire/flopwire/issues/58)
* **plugins:** a newer flopwire on PATH beats a stale recorded path ([113bb43](https://github.com/flopwire/flopwire/commit/113bb4383fe0e16de5f4951f50cf08829bd262ee))
* **plugins:** Codex SessionEnd hook timeout 3 s ([3471d8c](https://github.com/flopwire/flopwire/commit/3471d8ca500325b3a69ed774dc8bf307299525fe))
* **plugins:** run the Codex Stop hook async so shell startup output cannot fail it ([ddf6ddc](https://github.com/flopwire/flopwire/commit/ddf6ddc5307b920a48b55b69b08114708874b2c2)), refs [#59](https://github.com/flopwire/flopwire/issues/59)
* **plugins:** the MCP server finds flopwire through the shim too ([efd7fcf](https://github.com/flopwire/flopwire/commit/efd7fcfe65aaf5d32eb6201b5db7bb2c753332b3))
* **presence:** bound uncertain holders and normalize idle clocks ([31a0aef](https://github.com/flopwire/flopwire/commit/31a0aef3140b93ddc133b551eb3e266a9f7138d2))
* preserve explicit source in read continuations ([84abec6](https://github.com/flopwire/flopwire/commit/84abec6cf6d3c17142139979985a6554be820061))
* **probe:** a Codex refresh skip that leaves no case is an error ([1bf38e4](https://github.com/flopwire/flopwire/commit/1bf38e4e89cce741c9182eef7882abfa3e4e1685))
* **probe:** a wrapper counts only when the model got it whole and answered it ([159d492](https://github.com/flopwire/flopwire/commit/159d492be8a923fafffee4c7edb56ebd3ccf5a8d))
* **probe:** catch re-delivery, keep logins safe, scrub the notes ([abb201b](https://github.com/flopwire/flopwire/commit/abb201b5f546e6e50f316753d71bdff6b59012dc))
* **probe:** judge delivery from the wrapper in the harness transcript ([b830b85](https://github.com/flopwire/flopwire/commit/b830b8514dbb0f11166c28e73d113d30d44acd40))
* **probe:** judge delivery from the wrapper in the harness transcript ([a0b94f2](https://github.com/flopwire/flopwire/commit/a0b94f297869469f069db409cd3533ecbb2f0e4f)), closes [#131](https://github.com/flopwire/flopwire/issues/131)
* **probe:** read-only Codex login with a refresh-due skip; no vacuous passes ([d117734](https://github.com/flopwire/flopwire/commit/d1177343fa6bda08baa01241974bc8ff9519764e))
* report historical hook shim failures in setup ([8023e17](https://github.com/flopwire/flopwire/commit/8023e172ecbd7e794e732a3c57b62b4c4b994797))
* retain read scope in grouped grep continuations ([d6545fc](https://github.com/flopwire/flopwire/commit/d6545fcc936f1db87baab23beb8031bb222d0825))
* retain shared hook failures for setup diagnostics ([2120981](https://github.com/flopwire/flopwire/commit/2120981f2ad2d84b54a65cb6f2dabe9cf69d0949))
* **retrieval:** a deadline that cuts a Postgres write ends the budget ([6fdfb8e](https://github.com/flopwire/flopwire/commit/6fdfb8ec027c0442522e869fd77ad03c5d80c7b2))
* **retrieval:** a deadline that cuts a Postgres write ends the budget ([8553115](https://github.com/flopwire/flopwire/commit/8553115f4dde7f0e8b00496cd2fbead82521214c)), closes [#121](https://github.com/flopwire/flopwire/issues/121)
* **retrieval:** a write cut by the caller's cancel is context.Canceled ([2db67a1](https://github.com/flopwire/flopwire/commit/2db67a1c45c47bef691b9975cdf86e7446c198b3))
* **server:** FLOPWIRE_BUS_RETENTION days past the largest duration are an error ([92f89e6](https://github.com/flopwire/flopwire/commit/92f89e6259cb89e3ccab6a1176561907c71c972a))
* **server:** wait for requests in flight before serve returns ([195635f](https://github.com/flopwire/flopwire/commit/195635f7787584151c176d41509dced549d544c1)), closes [#70](https://github.com/flopwire/flopwire/issues/70)
* **setup:** carry on past a logged-out Devin ([e3d0057](https://github.com/flopwire/flopwire/commit/e3d0057b786e494fc1e7f01ff1e71dc1f543f05b)), refs [#60](https://github.com/flopwire/flopwire/issues/60)
* **setup:** codex --check names the Codex version its hook hash copies ([bb91d09](https://github.com/flopwire/flopwire/commit/bb91d09a0c7c44b6ffc8c02f05093f100f8a6511))
* **setup:** codex --check reads Codex's files instead of starting app-server ([c619614](https://github.com/flopwire/flopwire/commit/c61961479da9d5e701bd180d4fdc8d1a1c2dd6b4)), refs [#59](https://github.com/flopwire/flopwire/issues/59)
* **setup:** Devin follow-ups from [#60](https://github.com/flopwire/flopwire/issues/60): logged-out Devin, hook-change warning, marketplace doc ([382da3a](https://github.com/flopwire/flopwire/commit/382da3a99a554f19c9559ec13ab99816dc347e86))
* **setup:** Devin's --check names a command the binary on PATH lacks ([89ab8e9](https://github.com/flopwire/flopwire/commit/89ab8e94f19f69acb4b66483f7fc5cde1761f912))
* **setup:** do not say a skipped Devin's plugin is not installed ([6ac78d4](https://github.com/flopwire/flopwire/commit/6ac78d4856c7dd0c9f78645d8911e89863d3df76))
* **setup:** judge the agent running by ping, not status ([4e8f7f7](https://github.com/flopwire/flopwire/commit/4e8f7f7e3e9f8252bd1c971cb323f46298e11e54))
* **setup:** name the marketplace Claude Code added, and install nothing from one not named flopwire ([9a3536f](https://github.com/flopwire/flopwire/commit/9a3536f2e2914f68e0654c4250df45ae7b0d4aba))
* **setup:** name the marketplace Claude Code added; verify user-scope install live ([fb93c0d](https://github.com/flopwire/flopwire/commit/fb93c0df2a6d136397e8f03946a1a7349078d662))
* **setup:** only report a stale flopwire marketplace, never remove it ([910c8c2](https://github.com/flopwire/flopwire/commit/910c8c2171c18a13ad6bfefbd07987bdd38f1aba))
* **setup:** read .mcp.json declines from the session's project entry ([93ba5d5](https://github.com/flopwire/flopwire/commit/93ba5d50006aabc96aecb76925c89cfe9c8012ad))
* **setup:** remove a wrongly named marketplace only when setup added it ([7959921](https://github.com/flopwire/flopwire/commit/79599218c9f9b0a0cb5e5c4dde756e7e64607eae))
* **setup:** remove plugins despite invalid search configuration ([4797b0a](https://github.com/flopwire/flopwire/commit/4797b0abfd12623b6fa628eb1c8460e951eeb3c4))
* **setup:** report any stale flopwire@flopwire install, also on install ([bc38d23](https://github.com/flopwire/flopwire/commit/bc38d23a5ca666a1e5b2493c67b64fbae2ca5771))
* **setup:** report shared search without requiring a local index ([d07fdd7](https://github.com/flopwire/flopwire/commit/d07fdd750ec8c9092b53da96a968298f53247855))
* **setup:** say when a running agent's credential is unknown ([17cdb51](https://github.com/flopwire/flopwire/commit/17cdb513a37e9a07d5079da7f64a4aebdd28c4fd))
* **setup:** show shared search without requiring a local index ([40b1475](https://github.com/flopwire/flopwire/commit/40b14759023e75df7984b91a201005d78c3d3f20))
* **setup:** side-effect-free codex --check; Codex subagent MCP sender; GitHub install check ([ff915b6](https://github.com/flopwire/flopwire/commit/ff915b6ceafd7421d51dc1c211e962cab7ce5eb3))
* **setup:** skip a logged-out Devin; any other harness error fails setup ([397dff1](https://github.com/flopwire/flopwire/commit/397dff19b0290482bbd29e25186eba64dcedb801)), refs [#60](https://github.com/flopwire/flopwire/issues/60)
* **setup:** warn about project .mcp.json and local-scope flopwire mcp servers ([88a8d22](https://github.com/flopwire/flopwire/commit/88a8d22d1fb345295db45bfa0dbe9bd584eae49b)), refs [#58](https://github.com/flopwire/flopwire/issues/58)
* **store:** preserve the deployed bus schema through a forward upgrade ([c99a87d](https://github.com/flopwire/flopwire/commit/c99a87d22fe8a83fc07766cdab826260d46ca885))
* sweep of plausible review findings ([#112](https://github.com/flopwire/flopwire/issues/112)-[#146](https://github.com/flopwire/flopwire/issues/146)) ([a715160](https://github.com/flopwire/flopwire/commit/a715160a9e45b40ff13942646053ca70c1feeb71))
* **sync:** address independent cooldown review findings ([54f06f4](https://github.com/flopwire/flopwire/commit/54f06f4c9a1f10182776c543670ec760daaa49a8))
* **sync:** bind credential updates to the initial device ([#190](https://github.com/flopwire/flopwire/issues/190)) ([38bf9db](https://github.com/flopwire/flopwire/commit/38bf9db74f12ef8b29b5437f994fa8daf96796f8))
* **sync:** honor server retry deadlines across session hooks ([cdcd15a](https://github.com/flopwire/flopwire/commit/cdcd15ab42c4d70c03f798c8ca44f2cfeffcd754))
* **sync:** keep upload drain responsive to cancellation ([9ac084d](https://github.com/flopwire/flopwire/commit/9ac084db78947850b4e5edc2d66fcb0fc337b04b))
* **sync:** reconcile restrictions when policy scopes exceed bounds ([#186](https://github.com/flopwire/flopwire/issues/186)) ([1b998e7](https://github.com/flopwire/flopwire/commit/1b998e795a379c72e21e1ce35cdfe1355f6ba47e))
* **sync:** respect Retry-After and preserve cooldowns across hooks ([4e2dec8](https://github.com/flopwire/flopwire/commit/4e2dec8a754c2f0c2e473edecd32d4298eb93d85))
* **synthcorpus:** give each synthetic repository its own git remote ([518f78f](https://github.com/flopwire/flopwire/commit/518f78fa086f38dfb48bc5ef3682fc774f3a7354))
* **synthcorpus:** give each synthetic repository its own git remote ([fcf6b3f](https://github.com/flopwire/flopwire/commit/fcf6b3f98a6bf110d69154926d36cb3ec1e8ef8b))
* **transcript:** bump claude and codex parser minors for hook context rows ([7a5b08b](https://github.com/flopwire/flopwire/commit/7a5b08b564ca60ac90aa584ec2a75ac3d576ca9e))
* upload verified CASS snapshots without reopening exports ([df214b4](https://github.com/flopwire/flopwire/commit/df214b4433753a0ad174d7222e5d7f1f8af292da))
* **vendorcloud:** a Claude event without sequence_num is skipped ([1d15ca1](https://github.com/flopwire/flopwire/commit/1d15ca16e3fcfe9b64cd02af537ddee8d8566664))
* **vendorcloud:** end a Claude session only on the vendor's record; skip events without a sequence number ([4de7bd1](https://github.com/flopwire/flopwire/commit/4de7bd1fb6eeda5ba35a5dd8811ea622e3ab6371))
* **vendorcloud:** read the session record as the route answers it ([8791633](https://github.com/flopwire/flopwire/commit/8791633a83f2a5a6da75082a63687d19cc43222a))


### Performance Improvements

* **agent:** scan captured Cowork families once per refresh ([8e26031](https://github.com/flopwire/flopwire/commit/8e260312f3ea94044d76e21e7da0486a0f6d0e9a))
* append changed opencode session export records ([e319764](https://github.com/flopwire/flopwire/commit/e319764e348651d124d0d05f18944bc34712f9d5))
* append changed opencode session exports ([634dbfe](https://github.com/flopwire/flopwire/commit/634dbfe4813b040922631e4eaeac65d6260b2b33))
* **devicebus:** a presence read writes only what changed ([92afabf](https://github.com/flopwire/flopwire/commit/92afabf610c5a9d5673339e7859733141e48dd16))
* **devicesync:** sync a live Devin session by appends, not whole exports ([7cf143e](https://github.com/flopwire/flopwire/commit/7cf143ed636f102d32c437bc22cffdfe1903a67d)), refs [#150](https://github.com/flopwire/flopwire/issues/150)
* **devin:** append to a session's export as it grows (devin-export@2) ([740a27d](https://github.com/flopwire/flopwire/commit/740a27d2e7f9aa52449423fb9c3431204e8a9b63)), refs [#150](https://github.com/flopwire/flopwire/issues/150)
* **devin:** sync a live Devin session by appended exports ([e17198a](https://github.com/flopwire/flopwire/commit/e17198ab4e0c690ff241b9f88f4e69c27fe19db9))
* **devin:** walk to the main chain side by side and stop at the meeting ([cb84a3d](https://github.com/flopwire/flopwire/commit/cb84a3de8f7574959766698fb20a6815a86607fe))
* grep's conversation step leaves since to the messages ([207efd5](https://github.com/flopwire/flopwire/commit/207efd5fc485ebbc80e5a10556741ae8d9d1856b))
* grep's conversation step leaves since to the messages ([5432d77](https://github.com/flopwire/flopwire/commit/5432d77b61a9814ac71f16898389adf07745ac82))
* **grep:** let since narrow the conversation prefilter ([576bbba](https://github.com/flopwire/flopwire/commit/576bbbadec61c9d638ecb14249477d8127ba2a20))
* **grep:** narrow the conversation step by since ([3597acc](https://github.com/flopwire/flopwire/commit/3597acc469c2b8ef59c3b0b3fdf1b506d31b3275)), closes [#165](https://github.com/flopwire/flopwire/issues/165)
* **localindex:** batch Cowork child evidence scans by verified parents ([fb76ac0](https://github.com/flopwire/flopwire/commit/fb76ac0e354259ddb155c31a13cf7f77c3932050))
* narrow grep to the filtered conversations before the trigram scan ([a30524b](https://github.com/flopwire/flopwire/commit/a30524b78b2e7bec38097562a1e7009882ba3434))
* narrow grep to the filtered conversations before the trigram scan ([801d880](https://github.com/flopwire/flopwire/commit/801d88004ee7ad441bf28c88ddb489ab625c4eed))
* narrow grep to the filtered conversations before the trigram scan ([aad1132](https://github.com/flopwire/flopwire/commit/aad113299a983246f0f0543e88c9dd81324f41d3))
* **retrieval:** match --repo by placement main checkout and remote, not a root list ([bbcd55f](https://github.com/flopwire/flopwire/commit/bbcd55fdc049821aab28346429e417c95ebbfe94))
