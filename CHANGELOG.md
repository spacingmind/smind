# Changelog

## [0.30.0](https://github.com/spacingmind/smind/compare/v0.29.5...v0.30.0) (2027-01-02)


### ⚠ BREAKING CHANGES

* `smind learn`, `smind workflow`, `smind steward`, their RPC methods, MCP tools and the `learning`, `workflows` and `steward` tool sets are gone. An automation that starts a saved workflow fails with a message.
* make the heavy workflows optional tool sets, off by default ([#1771](https://github.com/spacingmind/smind/issues/1771))

### Features

* close the agent flexibility gaps ([#1777](https://github.com/spacingmind/smind/issues/1777)) ([5ad0264](https://github.com/spacingmind/smind/commit/5ad02646fcaf1e3cb505088516f2cfbaea7ea344)), closes [#1776](https://github.com/spacingmind/smind/issues/1776)
* **macos:** keep crash reports only after the user agrees ([#1750](https://github.com/spacingmind/smind/issues/1750)) ([42bac41](https://github.com/spacingmind/smind/commit/42bac4129482f342a4fb24a970a6e0f86900f422))
* **macos:** native macOS client with sidebar, chat, tasks and terminal ([#1720](https://github.com/spacingmind/smind/issues/1720)) ([#1724](https://github.com/spacingmind/smind/issues/1724)) ([8596219](https://github.com/spacingmind/smind/commit/85962192894f003ba329f5839925453a194df8ab))
* **macos:** shortcuts of more than one step, as in the web app ([#1749](https://github.com/spacingmind/smind/issues/1749)) ([1f26a43](https://github.com/spacingmind/smind/commit/1f26a43cc03e8fe114035f88478c77de93891d0a))
* make the heavy workflows optional tool sets, off by default ([#1771](https://github.com/spacingmind/smind/issues/1771)) ([29f819e](https://github.com/spacingmind/smind/commit/29f819e5c1c2e298c2258fa1f6eed22e959e5c06))


### Bug Fixes

* **macos:** a seen request stays on the Inbox badge until it is answered ([#1767](https://github.com/spacingmind/smind/issues/1767)) ([670cbaa](https://github.com/spacingmind/smind/commit/670cbaa3f8e8890b2ae09349f63148327d1262b0))
* **macos:** faults found in the hands-on test of plugins, inbox and updates ([#1752](https://github.com/spacingmind/smind/issues/1752)) ([938cda7](https://github.com/spacingmind/smind/commit/938cda79471aebf111cc86ac207fcefbc01d60a6))
* **macos:** faults found in the hands-on test of sidebar, chat and tasks ([#1751](https://github.com/spacingmind/smind/issues/1751)) ([b26f4c0](https://github.com/spacingmind/smind/commit/b26f4c05e559e414b48ce1c114297bf6cf7f2d5c))
* **macos:** faults found in the QA pass ([#1761](https://github.com/spacingmind/smind/issues/1761), bugs 2-11) ([#1764](https://github.com/spacingmind/smind/issues/1764)) ([0b486a2](https://github.com/spacingmind/smind/commit/0b486a2433e339fd2f514cbea3b6e45966442b12))
* **macos:** keep drafts, show unsent prompts and close the gaps of the connection ([#1758](https://github.com/spacingmind/smind/issues/1758)) ([a6a1a81](https://github.com/spacingmind/smind/commit/a6a1a81fec53fe295c5cedd2dbaeb6bddaa76e6a))
* **macos:** minor findings of the review ([#1746](https://github.com/spacingmind/smind/issues/1746)) ([#1766](https://github.com/spacingmind/smind/issues/1766)) ([aba5504](https://github.com/spacingmind/smind/commit/aba55040a6b6ef74203968e021c0bd530deb70db))
* **macos:** show the first line of a diff, and send typing to the pane that was clicked ([#1769](https://github.com/spacingmind/smind/issues/1769)) ([fe26dd4](https://github.com/spacingmind/smind/commit/fe26dd44b3cd15e298fa9d7dac62a888a18e8619))
* **macos:** work area, money fields and terminal, with the window tests ([#1763](https://github.com/spacingmind/smind/issues/1763)) ([c734a97](https://github.com/spacingmind/smind/commit/c734a976e9ab173665b4a3a80ece4d9cd9fc6416))
* plugin panel command names, and Add host with a password ([#1755](https://github.com/spacingmind/smind/issues/1755)) ([934d9fc](https://github.com/spacingmind/smind/commit/934d9fc03d29b73147d8f77693091d1a9d076c2e))
* **relay:** hold the sender back for a slow attached peer instead of evicting ([#1732](https://github.com/spacingmind/smind/issues/1732)) ([#1757](https://github.com/spacingmind/smind/issues/1757)) ([48eba90](https://github.com/spacingmind/smind/commit/48eba900e683d4a5eb874a4adb0ad8e158d47f17))
* **relay:** retire the public relay ([#1780](https://github.com/spacingmind/smind/issues/1780)) ([0a6f493](https://github.com/spacingmind/smind/commit/0a6f4933b4172d3ebc0048089b232412061befd7))
* **store:** compare run windows as instants, not as text ([#1762](https://github.com/spacingmind/smind/issues/1762)) ([d014a07](https://github.com/spacingmind/smind/commit/d014a071df6543966866b99d12839abb394a4e85))
* **terminal:** end the session when the shell exits on macOS and Linux ([#1721](https://github.com/spacingmind/smind/issues/1721)) ([#1723](https://github.com/spacingmind/smind/issues/1723)) ([bf52268](https://github.com/spacingmind/smind/commit/bf52268efc3781ccd5c81ec942bf6698aafeaff7))
* **web:** keep the fields a settings form does not show when it saves ([#1754](https://github.com/spacingmind/smind/issues/1754)) ([db9203e](https://github.com/spacingmind/smind/commit/db9203ea73771c6920c201d9647edfcec1411e6f))
* **web:** one row per steer, and a fork keeps the settings of its turn ([#1748](https://github.com/spacingmind/smind/issues/1748)) ([a2f0a67](https://github.com/spacingmind/smind/commit/a2f0a6735f0c16633f51981be4c0b3e4e3dbe9ad))
* **web:** show every inbox kind, and unknown kinds under Other ([#1753](https://github.com/spacingmind/smind/issues/1753)) ([9338e42](https://github.com/spacingmind/smind/commit/9338e42cb21445dad4b9a34d11e64ab6f10e46fc))
* **wsapi:** send session notes on run.attach and task.prompt ([#1756](https://github.com/spacingmind/smind/issues/1756)) ([e091b31](https://github.com/spacingmind/smind/commit/e091b31072ba1f846694239b2bb9a7a13bfb6ec1))


### Code Refactoring

* remove learning, saved workflows and Steward reviews, hide what is off ([#1775](https://github.com/spacingmind/smind/issues/1775)) ([615f4e3](https://github.com/spacingmind/smind/commit/615f4e360b47b7d00bcd84d9e6179b471f096a4a))

## [0.29.5](https://github.com/spacingmind/smind/compare/v0.29.4...v0.29.5) (2026-12-22)


### Features

* **ui:** syntax highlighting in the file editor ([#1077](https://github.com/spacingmind/smind/issues/1077) A-04) ([#1698](https://github.com/spacingmind/smind/issues/1698)) ([a6c6192](https://github.com/spacingmind/smind/commit/a6c6192214ab4f7469a98751a6be618edb6a0031))


### Bug Fixes

* **browser:** authenticate the Windows pipe's server end ([#1710](https://github.com/spacingmind/smind/issues/1710)) ([ca0dad2](https://github.com/spacingmind/smind/commit/ca0dad251234a8e78e214587834342091f8f9445)), closes [#1055](https://github.com/spacingmind/smind/issues/1055)
* **e2e:** stabilize J47, A-12, and UC-C1-08 flaky specs ([#1700](https://github.com/spacingmind/smind/issues/1700)) ([#1705](https://github.com/spacingmind/smind/issues/1705)) ([81c115a](https://github.com/spacingmind/smind/commit/81c115a43f5e2669e031e8f9c1e33db65a729fe2))
* **e2e:** stabilize S-01 automation chip spec on shared CI daemon ([#1077](https://github.com/spacingmind/smind/issues/1077)) ([#1709](https://github.com/spacingmind/smind/issues/1709)) ([01f64a6](https://github.com/spacingmind/smind/commit/01f64a6f7acb186b64c7634022f833c5dc4cffe8))
* **relay:** close idle test connections in mux_test ([#1431](https://github.com/spacingmind/smind/issues/1431)) ([#1701](https://github.com/spacingmind/smind/issues/1701)) ([d334ccd](https://github.com/spacingmind/smind/commit/d334ccd50ae4d30dcdb4883d66726e90d15661b6))
* **stall:** a finished task tree is not stalled ([#1077](https://github.com/spacingmind/smind/issues/1077) A-07) ([#1697](https://github.com/spacingmind/smind/issues/1697)) ([9d14327](https://github.com/spacingmind/smind/commit/9d14327339154e91c40081c338a9b4676635191d))
* **stall:** treat end_turn and completed stop reasons as finished ([#1711](https://github.com/spacingmind/smind/issues/1711)) ([fcc4434](https://github.com/spacingmind/smind/commit/fcc4434f8cb2a9e55edf55bc04eeb8ab1d0e8a9e))
* **usage:** fall back to runs.model when grouping run usage by model ([#1708](https://github.com/spacingmind/smind/issues/1708)) ([15eeefc](https://github.com/spacingmind/smind/commit/15eeefc71a83db42825a8f5df32ed52fe85d3f6e))
* **wsapi:** make the package pass on Windows apart from the plugin fixtures ([#1716](https://github.com/spacingmind/smind/issues/1716)) ([78b7488](https://github.com/spacingmind/smind/commit/78b74886d8aba78271b2c58b84ec6526bbb323e4))

## [0.29.4](https://github.com/spacingmind/smind/compare/v0.29.3...v0.29.4) (2026-12-21)


### Features

* **browser:** harden the desktop preview and persist workspace profiles ([#1055](https://github.com/spacingmind/smind/issues/1055)) ([#1689](https://github.com/spacingmind/smind/issues/1689)) ([f095d93](https://github.com/spacingmind/smind/commit/f095d93d93b58896afb07459ad5f43aa7e548471))
* **claude:** explicitly disable Code Mode by default after [#1105](https://github.com/spacingmind/smind/issues/1105) spike ([#1105](https://github.com/spacingmind/smind/issues/1105)) ([#1690](https://github.com/spacingmind/smind/issues/1690)) ([e8ec583](https://github.com/spacingmind/smind/commit/e8ec583119163645024a6765767dd597757d4968))
* **codemode:** add smind-code PTC MCP runtime for Claude Agent SDK and all harnesses ([#1695](https://github.com/spacingmind/smind/issues/1695)) ([#1696](https://github.com/spacingmind/smind/issues/1696)) ([3fd3278](https://github.com/spacingmind/smind/commit/3fd3278a053048655a4b90b9e8fe6eb3a605b9e0))
* **eval:** scheduled eval runner with budget cap and tracking issue ([#1418](https://github.com/spacingmind/smind/issues/1418)) ([#1686](https://github.com/spacingmind/smind/issues/1686)) ([75da681](https://github.com/spacingmind/smind/commit/75da68191341b20b211dcff2ffb0d5dbd3368ee3))
* **guardrail:** opt-in content guardrails on prompts and smind tool results ([#1155](https://github.com/spacingmind/smind/issues/1155)) ([#1682](https://github.com/spacingmind/smind/issues/1682)) ([5baaea3](https://github.com/spacingmind/smind/commit/5baaea366d15f77dccb1a48ab4b50b2ba9e971fd))
* **relay:** add mux listener, Enrol RPC with abuse limits, and relay connect CLI ([#1062](https://github.com/spacingmind/smind/issues/1062)) ([#1691](https://github.com/spacingmind/smind/issues/1691)) ([6ed71a4](https://github.com/spacingmind/smind/commit/6ed71a4b243b4b98d742d3be8768896fd7f07bc7))


### Bug Fixes

* **e2e:** close the compact picker on Escape and end the stubbed browser session ([#1692](https://github.com/spacingmind/smind/issues/1692)) ([c7d5767](https://github.com/spacingmind/smind/commit/c7d57677811d821e088d66f259f02dfd6c38cf44))

## [0.29.3](https://github.com/spacingmind/smind/compare/v0.29.2...v0.29.3) (2026-12-20)


### Features

* count reverts of a goal's merged pull requests ([#1587](https://github.com/spacingmind/smind/issues/1587)) ([#1669](https://github.com/spacingmind/smind/issues/1669)) ([70eacc1](https://github.com/spacingmind/smind/commit/70eacc15fbf2d005a4a4416e53fb00d45f69494c))
* drop the model proxy's request log and routing tables ([#1674](https://github.com/spacingmind/smind/issues/1674)) ([09c18f1](https://github.com/spacingmind/smind/commit/09c18f1fcea846a7199c8751b7a73b36aa0902ab))
* drop the plan-window share from the goal spend ledger ([#1574](https://github.com/spacingmind/smind/issues/1574)) ([#1671](https://github.com/spacingmind/smind/issues/1671)) ([0c5621a](https://github.com/spacingmind/smind/commit/0c5621ac27e18b39784b98487cdae9f177faf8da))
* **fleet:** add a project on a connected host ([#1142](https://github.com/spacingmind/smind/issues/1142)) ([#1678](https://github.com/spacingmind/smind/issues/1678)) ([fa2bf1e](https://github.com/spacingmind/smind/commit/fa2bf1e86cbc8a37af85bc92f2818ce8676ae7f1))
* goal runner starts the Support seat on new issues and Discussions ([#1585](https://github.com/spacingmind/smind/issues/1585)) ([#1667](https://github.com/spacingmind/smind/issues/1667)) ([87b8bec](https://github.com/spacingmind/smind/commit/87b8becf8c2a1e6cb1158b18759e61784fc50b90))
* **goals:** show the evidence for a goal's autonomy level ([#1663](https://github.com/spacingmind/smind/issues/1663)) ([9ad0d76](https://github.com/spacingmind/smind/commit/9ad0d769bd8dd60410b06b3a1bf081562f310859))
* import Warp YAML themes in Appearance ([#1157](https://github.com/spacingmind/smind/issues/1157)) ([#1673](https://github.com/spacingmind/smind/issues/1673)) ([d69c7c6](https://github.com/spacingmind/smind/commit/d69c7c61a843dd86be9cb2fb76103e4f5a8320b7))
* lazy plugin MCP servers behind a search-and-call proxy ([#1283](https://github.com/spacingmind/smind/issues/1283)) ([#1672](https://github.com/spacingmind/smind/issues/1672)) ([dad8663](https://github.com/spacingmind/smind/commit/dad86630cf8a6da24d8fcd9e1bd59250be8f1765))
* run the builder gate inside the OS sandbox where the host has one ([#1670](https://github.com/spacingmind/smind/issues/1670)) ([fb43c36](https://github.com/spacingmind/smind/commit/fb43c36c6ecf002d0a8af52891c2e17b903cb22a))
* **sidebar:** hide workspaces another client added ([#1142](https://github.com/spacingmind/smind/issues/1142)) ([#1677](https://github.com/spacingmind/smind/issues/1677)) ([60c756a](https://github.com/spacingmind/smind/commit/60c756ab568cb0b0b0e51bf2c7559b3a42d6af0a))
* Workflows section on the Automations page ([#1668](https://github.com/spacingmind/smind/issues/1668)) ([20db0bb](https://github.com/spacingmind/smind/commit/20db0bbe965ef20229396941a4b3ef1074709b11))
* **workflow:** workflow_start MCP tool for workflows the Human opts in ([#1294](https://github.com/spacingmind/smind/issues/1294)) ([#1675](https://github.com/spacingmind/smind/issues/1675)) ([87a45a0](https://github.com/spacingmind/smind/commit/87a45a0971117867eb6bf123aa16becd5051a668))


### Bug Fixes

* **admission:** name the Human's grant command when a supervisor send is refused ([#1201](https://github.com/spacingmind/smind/issues/1201)) ([#1676](https://github.com/spacingmind/smind/issues/1676)) ([5f48a23](https://github.com/spacingmind/smind/commit/5f48a23a1cd4d5d8cac3487ac1ba58246c04928a))
* release-please bumps the desktop Cargo.lock files ([#1666](https://github.com/spacingmind/smind/issues/1666)) ([d98f02c](https://github.com/spacingmind/smind/commit/d98f02c308ed9ff159d6eb7de1c6292b64bb817a)), closes [#1664](https://github.com/spacingmind/smind/issues/1664)

## [0.29.2](https://github.com/spacingmind/smind/compare/v0.29.1...v0.29.2) (2026-12-18)


### Features

* action classes for MCP tools and an outbound action log ([#1583](https://github.com/spacingmind/smind/issues/1583)) ([#1640](https://github.com/spacingmind/smind/issues/1640)) ([7305655](https://github.com/spacingmind/smind/commit/7305655c5433aeaa1d65645cd1fd992055aad872))
* active goals share run slots and daily spend by weight ([#1590](https://github.com/spacingmind/smind/issues/1590)) ([#1638](https://github.com/spacingmind/smind/issues/1638)) ([02fa792](https://github.com/spacingmind/smind/commit/02fa7924d39d0d4f52311605b0a10eb4c7b57032))
* auto-enqueue pull requests on a validated head ([#1420](https://github.com/spacingmind/smind/issues/1420)) ([#1646](https://github.com/spacingmind/smind/issues/1646)) ([9d4da77](https://github.com/spacingmind/smind/commit/9d4da77d301951c14862dbf7b52ff7800651098a))
* autonomy levels gate goal steps and record changes ([#1587](https://github.com/spacingmind/smind/issues/1587)) ([#1630](https://github.com/spacingmind/smind/issues/1630)) ([03e20a1](https://github.com/spacingmind/smind/commit/03e20a163b9f146e43678066eafe38636ed3acab))
* bundled fast tools stage 1 (read-only search, outlines, slices) ([#1296](https://github.com/spacingmind/smind/issues/1296)) ([#1652](https://github.com/spacingmind/smind/issues/1652)) ([cde0697](https://github.com/spacingmind/smind/commit/cde06976f8326e964c20aa830904d536141beea8))
* capacity nudge offers goal work first ([#1581](https://github.com/spacingmind/smind/issues/1581)) ([#1635](https://github.com/spacingmind/smind/issues/1635)) ([adb8bfa](https://github.com/spacingmind/smind/commit/adb8bfad7712a7746fcbceb7bed729d388d67812))
* Chief of Staff seat proposes goal priority and quota ([#1589](https://github.com/spacingmind/smind/issues/1589)) ([#1637](https://github.com/spacingmind/smind/issues/1637)) ([d48b7cd](https://github.com/spacingmind/smind/commit/d48b7cddecce21224668f0a706787d8044580a1f))
* company profile in the first prompt ([#1573](https://github.com/spacingmind/smind/issues/1573)) ([#1626](https://github.com/spacingmind/smind/issues/1626)) ([e6094e9](https://github.com/spacingmind/smind/commit/e6094e97b4fdac8d04a561300daf6f12e9bd7427))
* daily goal digest and goal alerts ([#1582](https://github.com/spacingmind/smind/issues/1582)) ([#1636](https://github.com/spacingmind/smind/issues/1636)) ([6c66340](https://github.com/spacingmind/smind/commit/6c663402586bc38fbb04ac1de9e21045311e1c74))
* **eval:** keep the Human's review labels as an eval dataset ([#1284](https://github.com/spacingmind/smind/issues/1284)) ([#1662](https://github.com/spacingmind/smind/issues/1662)) ([ce7255c](https://github.com/spacingmind/smind/commit/ce7255c2863236c471e67d6065a083ccfdd907b7))
* fast_check runs several check commands in one call ([#1659](https://github.com/spacingmind/smind/issues/1659)) ([0da9320](https://github.com/spacingmind/smind/commit/0da9320e48959b2d13fa037f789851eaf493676b))
* fast_edit applies multi-file replacements as one change ([#1660](https://github.com/spacingmind/smind/issues/1660)) ([4866f51](https://github.com/spacingmind/smind/commit/4866f5116428b3caa16b343546bf526b5bba3c84)), closes [#1654](https://github.com/spacingmind/smind/issues/1654)
* goal criteria scripts and regressions ([#1576](https://github.com/spacingmind/smind/issues/1576)) ([#1632](https://github.com/spacingmind/smind/issues/1632)) ([14370f5](https://github.com/spacingmind/smind/commit/14370f52c23da3fdc9467af7217a93f12fa6fc2f))
* goal decisions in the Inbox ([#1579](https://github.com/spacingmind/smind/issues/1579)) ([#1629](https://github.com/spacingmind/smind/issues/1629)) ([787bd69](https://github.com/spacingmind/smind/commit/787bd69e727c718557dc1ba362a50aa49054d183))
* goal page shows progress, spend, linked work and pending decisions; mobile goals list ([#1575](https://github.com/spacingmind/smind/issues/1575)) ([#1661](https://github.com/spacingmind/smind/issues/1661)) ([415b7dd](https://github.com/spacingmind/smind/commit/415b7ddbedbd3a5ff5a2f04c0d069bd48db9fc16))
* goal planner skill and goal_plan_submit ([#1577](https://github.com/spacingmind/smind/issues/1577)) ([#1633](https://github.com/spacingmind/smind/issues/1633)) ([797f2da](https://github.com/spacingmind/smind/commit/797f2daec1483beba1374c2861d5f3e6eca998f9))
* goal runner loop with stop conditions ([#1580](https://github.com/spacingmind/smind/issues/1580)) ([#1639](https://github.com/spacingmind/smind/issues/1639)) ([97ce9d6](https://github.com/spacingmind/smind/commit/97ce9d677fcbd918606707fe2f000169ddae04bc))
* goal spend ledger and budget stop ([#1574](https://github.com/spacingmind/smind/issues/1574)) ([#1631](https://github.com/spacingmind/smind/issues/1631)) ([21ce43b](https://github.com/spacingmind/smind/commit/21ce43b4a20f52096285cc69147f2b7be9e4b024))
* goal store, CLI and human-only RPCs ([#1572](https://github.com/spacingmind/smind/issues/1572)) ([#1627](https://github.com/spacingmind/smind/issues/1627)) ([102698b](https://github.com/spacingmind/smind/commit/102698be8c04f78b7ddad929a5c158bf6f4c0637))
* Growth pack with drafted release notes, changelog and docs link reports ([#1643](https://github.com/spacingmind/smind/issues/1643)) ([9de7ebe](https://github.com/spacingmind/smind/commit/9de7ebe30b3863aa0e69e7d85e895c7716ee07d5))
* open issues and tasks from an approved goal plan ([#1578](https://github.com/spacingmind/smind/issues/1578)) ([#1634](https://github.com/spacingmind/smind/issues/1634)) ([0ef9d82](https://github.com/spacingmind/smind/commit/0ef9d82af1f02b50c9a2d579fc97782d2ca68f08))
* per-goal connection grants with a class ceiling ([#1584](https://github.com/spacingmind/smind/issues/1584)) ([#1641](https://github.com/spacingmind/smind/issues/1641)) ([cefbfd9](https://github.com/spacingmind/smind/commit/cefbfd9dfdc0cda6048657a18263eb43f9e5a794))
* plugin Inbox notices with deploy-on-merge and board-sync examples ([#1656](https://github.com/spacingmind/smind/issues/1656)) ([dfe7a82](https://github.com/spacingmind/smind/commit/dfe7a8245ab5591cbb3d429d29d1c20f025aa926))
* smind update --from-source builds and installs a git ref ([#1424](https://github.com/spacingmind/smind/issues/1424)) ([#1651](https://github.com/spacingmind/smind/issues/1651)) ([d0e93cd](https://github.com/spacingmind/smind/commit/d0e93cdd2fcbf244aa5c7bc05c764221ffe60bb4))
* standing rules for outbound goal calls with a cancel window and a daily cap ([#1588](https://github.com/spacingmind/smind/issues/1588)) ([#1644](https://github.com/spacingmind/smind/issues/1644)) ([80b6520](https://github.com/spacingmind/smind/commit/80b6520d363ed0cc7d50a1eddf78f30138077019))
* Support pack with drafted replies that wait for the Human ([#1585](https://github.com/spacingmind/smind/issues/1585)) ([#1642](https://github.com/spacingmind/smind/issues/1642)) ([3df5a16](https://github.com/spacingmind/smind/commit/3df5a160201d0522bfcc4981ca66367674bbc165))
* web and mobile switch for per-workspace auto-enqueue ([#1647](https://github.com/spacingmind/smind/issues/1647)) ([#1648](https://github.com/spacingmind/smind/issues/1648)) ([621e402](https://github.com/spacingmind/smind/commit/621e402a6e7ebf0379b00d8006546e69da3cac3b))
* **web:** goals list and goal page ([#1575](https://github.com/spacingmind/smind/issues/1575)) ([#1628](https://github.com/spacingmind/smind/issues/1628)) ([6c69728](https://github.com/spacingmind/smind/commit/6c697284acd344b32c1a7d5243e73512035c55b7))
* **web:** Settings -&gt; Memory to review the scoped agent memory ([#1293](https://github.com/spacingmind/smind/issues/1293)) ([#1624](https://github.com/spacingmind/smind/issues/1624)) ([f5c1219](https://github.com/spacingmind/smind/commit/f5c1219fe915e33b5a1b5d896c5c0011cd59f625))

## [0.29.1](https://github.com/spacingmind/smind/compare/v0.29.0...v0.29.1) (2026-12-15)


### Features

* **appearance:** sync appearance settings per setting group ([#1300](https://github.com/spacingmind/smind/issues/1300)) ([#1619](https://github.com/spacingmind/smind/issues/1619)) ([753ef76](https://github.com/spacingmind/smind/commit/753ef7621e9683dfeb74b0e7792f8978c980fa88))
* **auth:** add optional users and roles (read-only, operator, admin, service-account) ([#1621](https://github.com/spacingmind/smind/issues/1621)) ([3aefdd9](https://github.com/spacingmind/smind/commit/3aefdd9f4b5560a6b7248ab2b8c3117e8a013916))
* **daemon:** give each copy of a machine image its own identity ([#1530](https://github.com/spacingmind/smind/issues/1530)) ([9ccaa3c](https://github.com/spacingmind/smind/commit/9ccaa3c554a80c148998abd6a71573bb1bf7e268)), closes [#1140](https://github.com/spacingmind/smind/issues/1140)
* **daemon:** optional per-run memory caps on Linux hosts ([#1531](https://github.com/spacingmind/smind/issues/1531)) ([766d938](https://github.com/spacingmind/smind/commit/766d938eb3651379ce9bf1e76259da45ab7562d4))
* **daemon:** restore each client's workspace, tabs and panes on reconnect ([#1535](https://github.com/spacingmind/smind/issues/1535)) ([26d0222](https://github.com/spacingmind/smind/commit/26d0222ae9d172b42d1d813f573305981870d0b9))
* **fleet:** pick a connected host for a new sub-task, gated by its grant ([#1534](https://github.com/spacingmind/smind/issues/1534)) ([02fbf90](https://github.com/spacingmind/smind/commit/02fbf904a2319461c55cecd4e0b68c082db9a3bb)), closes [#1142](https://github.com/spacingmind/smind/issues/1142)
* **knowledge:** workspace knowledge search (keyword first, optional embeddings) ([#1617](https://github.com/spacingmind/smind/issues/1617)) ([868d85a](https://github.com/spacingmind/smind/commit/868d85ad0eb09da649d4c5ab80b1422dc871d615))
* **line:** add smind line report for per-station and per-seat metrics ([#1433](https://github.com/spacingmind/smind/issues/1433)) ([#1600](https://github.com/spacingmind/smind/issues/1600)) ([2b64d43](https://github.com/spacingmind/smind/commit/2b64d433ec8e49b31be4ed42e85e326418e3f363))
* **memory:** MCP tools memory_write and memory_search ([#1293](https://github.com/spacingmind/smind/issues/1293)) ([#1596](https://github.com/spacingmind/smind/issues/1596)) ([b194dbd](https://github.com/spacingmind/smind/commit/b194dbd97cf4420a49080458aeb57808e67b97d9))
* **memory:** scoped agent memory store, RPCs, prompt read and CLI ([#1293](https://github.com/spacingmind/smind/issues/1293)) ([#1594](https://github.com/spacingmind/smind/issues/1594)) ([8e99052](https://github.com/spacingmind/smind/commit/8e99052d31128af4cea49110a32488f05f1ecb2b))
* **mobile:** add an Appearance settings screen ([#1558](https://github.com/spacingmind/smind/issues/1558)) ([1362661](https://github.com/spacingmind/smind/commit/13626619cf78aa43454e87ef897b996748c1dd0d)), closes [#1163](https://github.com/spacingmind/smind/issues/1163)
* **mobile:** sync appearance settings per setting group ([#1300](https://github.com/spacingmind/smind/issues/1300)) ([#1620](https://github.com/spacingmind/smind/issues/1620)) ([7cde553](https://github.com/spacingmind/smind/commit/7cde55356376fad2a6f1416688fe9df5f313bf11))
* **runs:** daemon-owned cross-provider chat timeline with seeded continuation and rewind ([#1295](https://github.com/spacingmind/smind/issues/1295)) ([#1618](https://github.com/spacingmind/smind/issues/1618)) ([bc6ce79](https://github.com/spacingmind/smind/commit/bc6ce7903f181ee2bc0c8a9312c360f1470a79ea))
* **runs:** fence seat-to-seat messages as untrusted data ([#1284](https://github.com/spacingmind/smind/issues/1284)) ([#1591](https://github.com/spacingmind/smind/issues/1591)) ([9d8f0b1](https://github.com/spacingmind/smind/commit/9d8f0b14e3dd212bde7bda5a54e3bd654353a736))
* **runs:** workspace snapshot and agent notes in a new chat's first prompt ([#1569](https://github.com/spacingmind/smind/issues/1569)) ([a384e9f](https://github.com/spacingmind/smind/commit/a384e9f8520f34e9eea42b48fd14590bdfcce474))
* show provider boundaries and carried history in the chat timeline ([#1539](https://github.com/spacingmind/smind/issues/1539)) ([a0bc118](https://github.com/spacingmind/smind/commit/a0bc11862932900265830b9d88a570cd6a555672)), closes [#1147](https://github.com/spacingmind/smind/issues/1147)
* **sshtarget:** run tasks on Linux SSH targets without a remote daemon ([#1297](https://github.com/spacingmind/smind/issues/1297)) ([#1622](https://github.com/spacingmind/smind/issues/1622)) ([1604069](https://github.com/spacingmind/smind/commit/1604069a440108c4851e814e45c71b241a44a695))
* **ui:** add density, zoom and transcript density to Appearance ([#1560](https://github.com/spacingmind/smind/issues/1560)) ([53925f9](https://github.com/spacingmind/smind/commit/53925f93898c7c7db9ab34a1ba4cabd6ed0de48d))
* **ui:** add usage history tab with provider panes, daily tokens and recent sessions ([#1561](https://github.com/spacingmind/smind/issues/1561)) ([502a098](https://github.com/spacingmind/smind/commit/502a09854be2d2e28b88406c110901f78b9c5f2d)), closes [#1131](https://github.com/spacingmind/smind/issues/1131)
* **ui:** import, manage and export custom themes in Appearance ([#1557](https://github.com/spacingmind/smind/issues/1557)) ([07fd4d7](https://github.com/spacingmind/smind/commit/07fd4d7a635e2a89c8ba939fb6288732a406ac63)), closes [#1157](https://github.com/spacingmind/smind/issues/1157)
* **ui:** separate terminal font and colour theme from the code font ([#1563](https://github.com/spacingmind/smind/issues/1563)) ([27cd1ce](https://github.com/spacingmind/smind/commit/27cd1ce4b7512b889c0213ca959d292dd78a3ee9))
* **ui:** show a plan-window pace estimate from cached usage ([#1532](https://github.com/spacingmind/smind/issues/1532)) ([d13a2ec](https://github.com/spacingmind/smind/commit/d13a2eca81cf3e2720b181bc2df2996a5b526912)), closes [#1119](https://github.com/spacingmind/smind/issues/1119)
* **ui:** shown-first model shortlist and shared profile glyphs in the composer picker ([#1562](https://github.com/spacingmind/smind/issues/1562)) ([40c5a49](https://github.com/spacingmind/smind/commit/40c5a49393fe3d2f104c8c49e037c3060b9aaf3e))
* **usage:** add per-run efficiency metrics, CLI and Usage overview tab ([#1171](https://github.com/spacingmind/smind/issues/1171)) ([#1599](https://github.com/spacingmind/smind/issues/1599)) ([e1c2429](https://github.com/spacingmind/smind/commit/e1c2429d9c92c7a77e18c424842b5d71f8ce2cec))
* **validation:** let the validator run its contract's commands ([#1211](https://github.com/spacingmind/smind/issues/1211)) ([#1598](https://github.com/spacingmind/smind/issues/1598)) ([7f34a16](https://github.com/spacingmind/smind/commit/7f34a169296587f10fa67dd43f7c3532173a9f3f))
* **web:** attach selected diff ranges and quoted context to review notes ([#1533](https://github.com/spacingmind/smind/issues/1533)) ([43603dd](https://github.com/spacingmind/smind/commit/43603ddd55965751a2346e33ccc37dc7528a91cd)), closes [#1120](https://github.com/spacingmind/smind/issues/1120)
* **workflow:** resumable linear pipelines on a workflow graph model ([#1294](https://github.com/spacingmind/smind/issues/1294)) ([#1595](https://github.com/spacingmind/smind/issues/1595)) ([af11014](https://github.com/spacingmind/smind/commit/af11014527b3c851a5817fd9e95b77ea5b61408c))
* **workspace:** turn the first-prompt workspace snapshot on by default ([#1170](https://github.com/spacingmind/smind/issues/1170)) ([#1597](https://github.com/spacingmind/smind/issues/1597)) ([dcec2da](https://github.com/spacingmind/smind/commit/dcec2daafe1c30fc6a18359206504c4ab56922ae))


### Bug Fixes

* **ciselect:** always run every test package that scans the whole tree ([#1519](https://github.com/spacingmind/smind/issues/1519)) ([#1593](https://github.com/spacingmind/smind/issues/1593)) ([de9eb3b](https://github.com/spacingmind/smind/commit/de9eb3b3f89903366961dd560b7f053f44831c32))
* **desktop:** route macOS Cmd+W to Close Window when no tab is open ([#1551](https://github.com/spacingmind/smind/issues/1551)) ([#1611](https://github.com/spacingmind/smind/issues/1611)) ([8b8fa46](https://github.com/spacingmind/smind/commit/8b8fa469857fb1d06f9599ce65493061c455bf89))
* **desktop:** sync desktop Cargo.lock versions to 0.29.0 and enforce --locked ([#1545](https://github.com/spacingmind/smind/issues/1545)) ([#1605](https://github.com/spacingmind/smind/issues/1605)) ([dd87532](https://github.com/spacingmind/smind/commit/dd875329ba66d609025603acf7108c8dbdb84811))
* **e2e:** prevent reload view-sync race, isolate config baseline, and cap weekly flake issue body ([#1565](https://github.com/spacingmind/smind/issues/1565)) ([#1616](https://github.com/spacingmind/smind/issues/1616)) ([bfbd79e](https://github.com/spacingmind/smind/commit/bfbd79e9ca0e558257e46629787da0ff5d651a83))
* **mobile:** align theme tokens with the web token table and guard drift ([#1559](https://github.com/spacingmind/smind/issues/1559)) ([6569e79](https://github.com/spacingmind/smind/commit/6569e79d6253b940834c146db325bed2954d0d65)), closes [#1075](https://github.com/spacingmind/smind/issues/1075)
* **permpolicy:** name out-of-worktree path in scope and Steward skip reasons ([#1526](https://github.com/spacingmind/smind/issues/1526)) ([#1602](https://github.com/spacingmind/smind/issues/1602)) ([bf041ba](https://github.com/spacingmind/smind/commit/bf041ba63092e5252f8a374aa8591d80f85b4ccb))
* **quota:** isolate per-server HTTP transport in fetchhttp tests ([#1527](https://github.com/spacingmind/smind/issues/1527)) ([#1603](https://github.com/spacingmind/smind/issues/1603)) ([2907f1c](https://github.com/spacingmind/smind/commit/2907f1c3b7a75f26ee7e0e7cee0e26dfc3f2e211))
* **relay:** keep the socket port in offers and document relay:// connect ([#1529](https://github.com/spacingmind/smind/issues/1529)) ([dd22979](https://github.com/spacingmind/smind/commit/dd229796c31c5216d0c08d399195eb2ecdaa6f06)), closes [#1093](https://github.com/spacingmind/smind/issues/1093)
* **release:** wait for ci job while CI run is still in progress ([#1522](https://github.com/spacingmind/smind/issues/1522)) ([#1601](https://github.com/spacingmind/smind/issues/1601)) ([5a580c4](https://github.com/spacingmind/smind/commit/5a580c44eaa9966a2c431f215d7678c13baf7958))
* **runs:** say when a turn ended waiting on a background job ([#1524](https://github.com/spacingmind/smind/issues/1524)) ([#1592](https://github.com/spacingmind/smind/issues/1592)) ([79f05eb](https://github.com/spacingmind/smind/commit/79f05ebc5d02f754dea5ce6abbaa499d2ae5f802))
* **security:** align secret redaction rules across learning and crash redactors ([#1566](https://github.com/spacingmind/smind/issues/1566)) ([#1613](https://github.com/spacingmind/smind/issues/1613)) ([830e894](https://github.com/spacingmind/smind/commit/830e8940d48bf12c664a9cfc30bdba7810972e42))
* **ui:** scope palette profile selection to the focused composer ([#1567](https://github.com/spacingmind/smind/issues/1567)) ([#1614](https://github.com/spacingmind/smind/issues/1614)) ([baa08f9](https://github.com/spacingmind/smind/commit/baa08f9743a5e13239dd32f7283e9efc1fa886a5))
* **ui:** visible chat tabpanel focus ring and plain bad-path wording (A-14, A-15, B-11) ([#1555](https://github.com/spacingmind/smind/issues/1555)) ([792e81e](https://github.com/spacingmind/smind/commit/792e81e56178488cdacd807927355d67bd427776)), closes [#1077](https://github.com/spacingmind/smind/issues/1077)
* **validation:** report a denied validator command as permission_denied ([#1570](https://github.com/spacingmind/smind/issues/1570)) ([84cff13](https://github.com/spacingmind/smind/commit/84cff13c6adad754959dff8734f59c675d0aa8bc))
* **web:** Shift+Tab skips a disabled permission mode; gateway-instance tests for [#1061](https://github.com/spacingmind/smind/issues/1061) ([#1537](https://github.com/spacingmind/smind/issues/1537)) ([891c175](https://github.com/spacingmind/smind/commit/891c175fb568def724e639b28162df63964d247b))

## [0.29.0](https://github.com/spacingmind/smind/compare/v0.28.0...v0.29.0) (2026-12-13)


### ⚠ Behaviour changes to know before upgrading

* **Lead-to-Peer brief check, off by default.** A profile with `brief: required` refuses an agent- or orchestrator-sent prompt that starts a chat when the brief lacks a required section (goal, constraints, files, commands, out of scope), and names the missing section. A missing stop condition only adds a warning. Human messages and follow-ups are never checked, and no built-in profile sets `brief: required` ([#1515](https://github.com/spacingmind/smind/issues/1515)).
* `task.create` / `task.send` results, and the MCP `task_new` / `task_send` output, gain an optional `warnings` field; older callers ignore it ([#1515](https://github.com/spacingmind/smind/issues/1515)).
* `handoff_submit` accepts `openQuestions` on a `blocked` handoff (at most 10, 500 bytes each) ([#1515](https://github.com/spacingmind/smind/issues/1515)).
* Two new example packs, `plugin-examples/guardrails/` and `plugin-examples/triage/`. In the guardrails pack, writes outside the worktree are denied by the built-in floor before any policy rule, so its copyable policy documents a deny there, not an ask ([#1521](https://github.com/spacingmind/smind/issues/1521), [#1525](https://github.com/spacingmind/smind/issues/1525)).


### Features

* **orchestration:** validate Lead-to-Peer briefs at send time ([#1281](https://github.com/spacingmind/smind/issues/1281)) ([#1515](https://github.com/spacingmind/smind/issues/1515)) ([9fe2b58](https://github.com/spacingmind/smind/commit/9fe2b58b48a516f54957c24c0983e8fc72670587))
* **plugins:** guardrails example pack for unattended runs ([#1286](https://github.com/spacingmind/smind/issues/1286)) ([#1521](https://github.com/spacingmind/smind/issues/1521)) ([42790bf](https://github.com/spacingmind/smind/commit/42790bfcdd0ac13a13abab0eeb1aa97c2f15d35c))
* **plugins:** starter pack demonstrates typed findings, untrusted input and typed briefs ([#1285](https://github.com/spacingmind/smind/issues/1285)) ([#1518](https://github.com/spacingmind/smind/issues/1518)) ([d9ffc1b](https://github.com/spacingmind/smind/commit/d9ffc1b35c2546254b4e11dd2549fd1aa01ab7e6))
* **plugins:** triage example pack ([#1287](https://github.com/spacingmind/smind/issues/1287)) ([#1525](https://github.com/spacingmind/smind/issues/1525)) ([8c25c61](https://github.com/spacingmind/smind/commit/8c25c61d00b83e5b515cf73daf9901397b2da638))

## [0.28.0](https://github.com/spacingmind/smind/compare/v0.27.0...v0.28.0) (2026-12-13)


### ⚠ Behaviour changes to know before upgrading

* **Steward Mode answers a Supervisor's own orchestration commands** (`smind task …`, `smind validation …` inside its task tree) and treats `gh` `--jq` / `-q` / `--template` arguments as filters, not paths ([#1511](https://github.com/spacingmind/smind/issues/1511)).
* **A Supervisor stopped by a daemon restart is resumed once.** In Steward Mode, or with the automation engine on, a `needs-continue` orchestration run interrupted by a restart gets one resume notice when the daemon starts ([#1509](https://github.com/spacingmind/smind/issues/1509)).
* **Held asks escalate.** With `permissions.onAskTimeout: hold`, an ask still held `permissions.heldAskMinutes` (default 10) after it was raised, while no Human is connected, sends one push and refreshes the Inbox ([#1509](https://github.com/spacingmind/smind/issues/1509)).
* **Plugin engines check:** development builds (`x.y.z-dev+sha`) are checked against their release version, and built-in packs skip the check, so the Engineering pack loads on a build from source ([#1513](https://github.com/spacingmind/smind/issues/1513)).
* New, off by default: the repeat-loop breaker (`orchestration.loopRepeats`), the parent-child exchange cap (`orchestration.maxParentChildExchanges`), a per-profile MCP `tools` allowlist (unset shows every tool) and `maxTurns` / `budgetUsd` caps in plugin profiles ([#1516](https://github.com/spacingmind/smind/issues/1516), [#1517](https://github.com/spacingmind/smind/issues/1517)).


### Features

* per-profile MCP tool allowlist and tool-selection errors ([#1283](https://github.com/spacingmind/smind/issues/1283)) ([#1517](https://github.com/spacingmind/smind/issues/1517)) ([95e0378](https://github.com/spacingmind/smind/commit/95e0378e50b874d3eeea370adb28e2241716d40a))
* **route:** record a structured routing decision for each child launch ([#1280](https://github.com/spacingmind/smind/issues/1280)) ([#1514](https://github.com/spacingmind/smind/issues/1514)) ([fd3bd5f](https://github.com/spacingmind/smind/commit/fd3bd5f85a9a9dd8a71947bba8dab83faef3075c))
* **runs:** plugin profile caps, repeat-loop breaker, exchange cap ([#1282](https://github.com/spacingmind/smind/issues/1282)) ([#1516](https://github.com/spacingmind/smind/issues/1516)) ([bdb2045](https://github.com/spacingmind/smind/commit/bdb2045eca8cfdff32f943f191cb6255774469e1))
* **runs:** resume a needs-continue Supervisor after daemon restart, escalate held asks ([#1422](https://github.com/spacingmind/smind/issues/1422)) ([#1509](https://github.com/spacingmind/smind/issues/1509)) ([b068343](https://github.com/spacingmind/smind/commit/b06834311bf32abcb9f96eea9bc210418e3a53b8))


### Bug Fixes

* **crash:** policy entry for held-ask escalation ([#1422](https://github.com/spacingmind/smind/issues/1422)) ([#1520](https://github.com/spacingmind/smind/issues/1520)) ([600bfd2](https://github.com/spacingmind/smind/commit/600bfd29f36ff6a7927903ccafc51e0afa35c0df))
* **permpolicy:** Steward allows Supervisor orchestration commands within its task tree ([#1493](https://github.com/spacingmind/smind/issues/1493)) ([#1511](https://github.com/spacingmind/smind/issues/1511)) ([461ea34](https://github.com/spacingmind/smind/commit/461ea34606e4ca126d2ee2645e8c234c25967161))
* **plugins:** engines check accepts -dev builds, builtin packs skip it ([#1494](https://github.com/spacingmind/smind/issues/1494)) ([#1513](https://github.com/spacingmind/smind/issues/1513)) ([68934cb](https://github.com/spacingmind/smind/commit/68934cb9d1d0fa95926caf8b0adaf7960d2f53ae))

## [0.27.0](https://github.com/spacingmind/smind/compare/v0.26.0...v0.27.0) (2026-12-12)


### ⚠ Behaviour changes to know before upgrading

* **Unanswered permission requests are held, not denied.** After the 5-minute timeout a request now stays open and the run waits on you (`running (waiting on the Human: permission held)`); approve or deny it later from the Inbox, the web card or `smind task approve|deny`. Set `permissions.onAskTimeout: deny` in `config.yaml` for the old behaviour ([#1490](https://github.com/spacingmind/smind/issues/1490)).
* **Steward Mode answers more on its own:** pushing the task's own branch, opening that branch's pull request against the task's base, and read-only command chains ([#1490](https://github.com/spacingmind/smind/issues/1490)).
* **A policy deny no longer ends the run.** The agent gets the rule and reason and continues; three denies of the same rule in one run cancel it ([#1508](https://github.com/spacingmind/smind/issues/1508)).
* **Seat preflight** checks the provider login, model and thinking level before `task_new` / `task_send` start a process, and refuses a seat that cannot run, naming the fix ([#1491](https://github.com/spacingmind/smind/issues/1491)).
* **Request log on by default:** every wsapi call writes one JSON line to `$SMIND_HOME/logs/wsapi-requests.jsonl`, rotated at 10 MB with 3 files kept; turn it off with `logging.requests: false` ([#1492](https://github.com/spacingmind/smind/issues/1492)).
* New, off by default: worktree GC (`automations.worktreeGc: true`, [#1507](https://github.com/spacingmind/smind/issues/1507)) and the Supervisor capacity nudge (`targetLeadCount`, [#1504](https://github.com/spacingmind/smind/issues/1504)).


### Features

* **automation:** worktree GC on the engine tick, guarded by the archive guard ([#1507](https://github.com/spacingmind/smind/issues/1507)) ([01c4028](https://github.com/spacingmind/smind/commit/01c4028d13fd908558a0ee69763147b486e9cf8b))
* **mcp:** read-only inbox_list and inbox_count for orchestration seats ([#1478](https://github.com/spacingmind/smind/issues/1478)) ([#1506](https://github.com/spacingmind/smind/issues/1506)) ([919c5da](https://github.com/spacingmind/smind/commit/919c5dafd34ec10c0bebc72c719fe5f5fc56eead))
* **preflight:** seat preflight on task_new, task_send, and profile check ([#1491](https://github.com/spacingmind/smind/issues/1491)) ([3b12c36](https://github.com/spacingmind/smind/commit/3b12c36e0d913fd4d7d4b7dcd5bea66f4b739fb7))
* **prwatch:** distinguish infra cancels from test failures and rerun infra once per head ([#1421](https://github.com/spacingmind/smind/issues/1421)) ([#1503](https://github.com/spacingmind/smind/issues/1503)) ([0fdc4bf](https://github.com/spacingmind/smind/commit/0fdc4bf8a8da21ca7902f10ab753a3649eb40261))
* **quota:** passive Claude plan usage per instance, persisted ([#1474](https://github.com/spacingmind/smind/issues/1474)) ([#1480](https://github.com/spacingmind/smind/issues/1480)) ([fe7d6c0](https://github.com/spacingmind/smind/commit/fe7d6c0de4121ab1e2736fb71af2996be4c64060))
* **runs:** daemon capacity nudge for idle Supervisors ([#1422](https://github.com/spacingmind/smind/issues/1422)) ([#1504](https://github.com/spacingmind/smind/issues/1504)) ([f96aa4e](https://github.com/spacingmind/smind/commit/f96aa4ec6a2311e7495003e51c1f9f8ba64bdf5b))
* **wsapi:** one-line-per-call rotating request log ([#1415](https://github.com/spacingmind/smind/issues/1415)) ([#1492](https://github.com/spacingmind/smind/issues/1492)) ([031e44d](https://github.com/spacingmind/smind/commit/031e44d2a0af95ae48b4c017e3c49b6d5af49c7f))


### Bug Fixes

* **crash:** name the capacity nudge goroutine sites ([#1422](https://github.com/spacingmind/smind/issues/1422)) ([#1510](https://github.com/spacingmind/smind/issues/1510)) ([ac72e71](https://github.com/spacingmind/smind/commit/ac72e71a4accc9fba9bbfbba958557675e8a5533))
* **inbox:** memoize fleet config per derive ([#1375](https://github.com/spacingmind/smind/issues/1375)) ([#1484](https://github.com/spacingmind/smind/issues/1484)) ([ec78f27](https://github.com/spacingmind/smind/commit/ec78f271466fbc4017312a433c5f2dd87d2670f1))
* make two tests independent of TMPDIR location and length ([#1471](https://github.com/spacingmind/smind/issues/1471)) ([#1486](https://github.com/spacingmind/smind/issues/1486)) ([1855d97](https://github.com/spacingmind/smind/commit/1855d97174c690a2ef0252e1540856caaf74df34))
* **permissions:** hold unanswered asks and allow scoped publishing ([#1490](https://github.com/spacingmind/smind/issues/1490)) ([bb3ed86](https://github.com/spacingmind/smind/commit/bb3ed86054924beab1ac32d45bf3a6214af123c1))
* **qaframes:** render validation card and fail on unexpected empty states ([#1215](https://github.com/spacingmind/smind/issues/1215)) ([#1498](https://github.com/spacingmind/smind/issues/1498)) ([eb5e5bd](https://github.com/spacingmind/smind/commit/eb5e5bd3da6bbe0e94959a5c87b655c4e1631c41))
* **runs:** a policy deny resumes the run, 3 denies of one rule cancel it ([#1508](https://github.com/spacingmind/smind/issues/1508)) ([999bd01](https://github.com/spacingmind/smind/commit/999bd01555eae27557ba0c22b02827de7637ba4d))
* **runs:** make budget breach stop reason sticky across turn end ([#1336](https://github.com/spacingmind/smind/issues/1336)) ([#1501](https://github.com/spacingmind/smind/issues/1501)) ([cda4f7b](https://github.com/spacingmind/smind/commit/cda4f7bae0573ae1ce35502f4a9d887f82d55d7e))
* **testutil:** scope HomeGuard manifest to worktree entries and git metadata ([#1502](https://github.com/spacingmind/smind/issues/1502)) ([cfb45c0](https://github.com/spacingmind/smind/commit/cfb45c075c1919c824b608c212a0e63bca597acc))
* **ui:** show a newly created task in its workspace list ([#1477](https://github.com/spacingmind/smind/issues/1477)) ([#1481](https://github.com/spacingmind/smind/issues/1481)) ([8bb8b6d](https://github.com/spacingmind/smind/commit/8bb8b6d7cdc4386e3d2b57363bd550e7dc024c5d))
* **web:** explain self-hosted relay, add copy buttons and links on pair screen ([#1487](https://github.com/spacingmind/smind/issues/1487)) ([#1495](https://github.com/spacingmind/smind/issues/1495)) ([1781d96](https://github.com/spacingmind/smind/commit/1781d9695e2abb5cb883bd1da0d53ec0d7e54d6e))
* **web:** finish event-bridge scoping and scroll-to-load timeline backfill ([#1370](https://github.com/spacingmind/smind/issues/1370), [#1371](https://github.com/spacingmind/smind/issues/1371)) ([#1482](https://github.com/spacingmind/smind/issues/1482)) ([e6a7212](https://github.com/spacingmind/smind/commit/e6a7212bafc0c3daf8d437f4a9ef6fb2cb70284e))
* **wsapi:** fail closed on validation CI-gate refresh errors and harden gate tests ([#1288](https://github.com/spacingmind/smind/issues/1288)) ([#1500](https://github.com/spacingmind/smind/issues/1500)) ([ac70b41](https://github.com/spacingmind/smind/commit/ac70b418630f5f8ba07639bf4f67c8abc25031c0))

## [0.26.0](https://github.com/spacingmind/smind/compare/v0.25.0...v0.26.0) (2026-12-09)


### Features

* **plugins:** built-in engineering pack ([#1476](https://github.com/spacingmind/smind/issues/1476)) ([41cb6f3](https://github.com/spacingmind/smind/commit/41cb6f3b9b4a98750d92abcd0fc63b482b62e6ca))
* Settings Hosts & About, Usage tabs/tokens, and per-provider docs ([#1472](https://github.com/spacingmind/smind/issues/1472)) ([07242e5](https://github.com/spacingmind/smind/commit/07242e5aae3b89741a21999f1b9dc31821dcd7a0))

## [0.25.0](https://github.com/spacingmind/smind/compare/v0.24.0...v0.25.0) (2026-12-09)


### Features

* **automation:** archive fired tasks when tree is finished ([#1106](https://github.com/spacingmind/smind/issues/1106)) ([#1109](https://github.com/spacingmind/smind/issues/1109)) ([eb8763f](https://github.com/spacingmind/smind/commit/eb8763faf46094602d1a84661c67e7fa8be7105f))
* **automation:** target an existing task chat ([#1225](https://github.com/spacingmind/smind/issues/1225)) ([#1237](https://github.com/spacingmind/smind/issues/1237)) ([221923d](https://github.com/spacingmind/smind/commit/221923de3ae61f369ae7cb709362693c882bd19b))
* **chat:** compact long conversations into a stored summary view ([#1151](https://github.com/spacingmind/smind/issues/1151)) ([#1328](https://github.com/spacingmind/smind/issues/1328)) ([5705429](https://github.com/spacingmind/smind/commit/5705429af0aac09dabb5d192d16fc5affae826c4))
* **config:** reload live keys without a restart ([#1235](https://github.com/spacingmind/smind/issues/1235)) ([#1241](https://github.com/spacingmind/smind/issues/1241)) ([49fca22](https://github.com/spacingmind/smind/commit/49fca228305cf181fe6f91d8225ba2dd0e5ea000))
* **daemon:** drain on upgrade, resume interrupted runs once, settle only with a handoff ([#1207](https://github.com/spacingmind/smind/issues/1207)) ([#1316](https://github.com/spacingmind/smind/issues/1316)) ([6a264c9](https://github.com/spacingmind/smind/commit/6a264c9a1d3ed9b766fbb0f22e2f0afe15fd2a50))
* **desktop:** clear message when the daemon refuses a newer database schema ([#1260](https://github.com/spacingmind/smind/issues/1260)) ([#1269](https://github.com/spacingmind/smind/issues/1269)) ([b1ed6b8](https://github.com/spacingmind/smind/commit/b1ed6b844bad59cef7ea2e284d60e8e541d28ca9))
* **desktop:** user-controllable vibrancy, opacity and task-window theme ([#1160](https://github.com/spacingmind/smind/issues/1160)) ([#1358](https://github.com/spacingmind/smind/issues/1358)) ([92e87c9](https://github.com/spacingmind/smind/commit/92e87c9c7e3ba8e5179072d778cb8b2e3fbd118b))
* **docs-site:** integrate Cloudflare AI Search modal and chat bubble UI ([#1199](https://github.com/spacingmind/smind/issues/1199)) ([2f9637c](https://github.com/spacingmind/smind/commit/2f9637cbf29701e04d8495b3515e75ffa00f0434))
* **docs:** serve documentation at spacingmind.com/docs ([#1102](https://github.com/spacingmind/smind/issues/1102)) ([#1104](https://github.com/spacingmind/smind/issues/1104)) ([0382dd6](https://github.com/spacingmind/smind/commit/0382dd63ef13f62aa3105b830eec68c3cfed67c8))
* **eval:** decision cases for Supervisor prompt and Steward planted commits ([#1414](https://github.com/spacingmind/smind/issues/1414)) ([#1445](https://github.com/spacingmind/smind/issues/1445)) ([b9c4c7c](https://github.com/spacingmind/smind/commit/b9c4c7c04044c807ea556d70c5992c19ffdf0437))
* **eval:** on-demand evaluation harness across providers ([#1153](https://github.com/spacingmind/smind/issues/1153)) ([#1304](https://github.com/spacingmind/smind/issues/1304)) ([deb17fc](https://github.com/spacingmind/smind/commit/deb17fc9ddf16483b60d400b9c6444f8e207af72))
* **events:** client resume from the journal with afterSeq (E2, [#1273](https://github.com/spacingmind/smind/issues/1273)) ([#1311](https://github.com/spacingmind/smind/issues/1311)) ([7cce27c](https://github.com/spacingmind/smind/commit/7cce27cc33ec867a0dd1d979b9f326ddae962b14))
* **events:** event journal, dispatcher and durable consumer cursors (E0, [#1230](https://github.com/spacingmind/smind/issues/1230)) ([#1234](https://github.com/spacingmind/smind/issues/1234)) ([0d35e84](https://github.com/spacingmind/smind/commit/0d35e8497fb11a92a4b0d5e07cb96fcd8979465a))
* **events:** explicit task_follow and event automations (E7, [#1276](https://github.com/spacingmind/smind/issues/1276)) ([#1329](https://github.com/spacingmind/smind/issues/1329)) ([85f594d](https://github.com/spacingmind/smind/commit/85f594d76a157b28c750643c019bc92373ae922e))
* **events:** live bus fed from the journal behind events.busFromJournal (E1, [#1272](https://github.com/spacingmind/smind/issues/1272)) ([#1301](https://github.com/spacingmind/smind/issues/1301)) ([f9ada3b](https://github.com/spacingmind/smind/commit/f9ada3bf4aad37f2ede0bcb48ea772abf33dfac7))
* **events:** progress and liveness from the journal (E6, [#1275](https://github.com/spacingmind/smind/issues/1275)) ([#1331](https://github.com/spacingmind/smind/issues/1331)) ([9c07fd1](https://github.com/spacingmind/smind/commit/9c07fd13bdd3a4af668a7c781b9485a4fadff4ae))
* **events:** push and inbox as durable journal consumers (E5, [#1274](https://github.com/spacingmind/smind/issues/1274)) ([#1315](https://github.com/spacingmind/smind/issues/1315)) ([8f1eb67](https://github.com/spacingmind/smind/commit/8f1eb674aa68867a33698af886627392a9180117))
* **events:** tree channel for a task tree (E9, [#1278](https://github.com/spacingmind/smind/issues/1278)) ([#1342](https://github.com/spacingmind/smind/issues/1342)) ([96b1b9b](https://github.com/spacingmind/smind/commit/96b1b9b0f87a6aade2ee825376087719bb46212a))
* **fleet:** fleet links subscribe to the peer journal (E8, [#1277](https://github.com/spacingmind/smind/issues/1277)) ([#1326](https://github.com/spacingmind/smind/issues/1326)) ([317e1d4](https://github.com/spacingmind/smind/commit/317e1d4a53011d31f84bc7fba9065077aef58f4f))
* **follows:** parents follow children by state; grant/send follows; idempotent notices (E3, [#1246](https://github.com/spacingmind/smind/issues/1246)) (v2) ([#1309](https://github.com/spacingmind/smind/issues/1309)) ([5d73b6d](https://github.com/spacingmind/smind/commit/5d73b6dc8c59b8c2f76908e7f27e7b86e8254646))
* **handoff:** builder gate runs the workspace verify command on the candidate SHA ([#1431](https://github.com/spacingmind/smind/issues/1431)) ([#1439](https://github.com/spacingmind/smind/issues/1439)) ([d39a0f3](https://github.com/spacingmind/smind/commit/d39a0f3d98ccad5aa548d4072e52ac9869a876ae))
* hostwatch core sampler, Source contract and config ([#1458](https://github.com/spacingmind/smind/issues/1458)) ([#1465](https://github.com/spacingmind/smind/issues/1465)) ([a4d140c](https://github.com/spacingmind/smind/commit/a4d140c9016ab03c7a9868069a6f0fcaf32163d0))
* hostwatch persistence, run.health host block and sample wiring ([#1459](https://github.com/spacingmind/smind/issues/1459)) ([#1467](https://github.com/spacingmind/smind/issues/1467)) ([30c718b](https://github.com/spacingmind/smind/commit/30c718b16dadf6bcc86f2f88571c384123397730))
* **hostwatch:** wire host-pressure advisories to live samples and config ([#1460](https://github.com/spacingmind/smind/issues/1460)) ([#1468](https://github.com/spacingmind/smind/issues/1468)) ([79c4f45](https://github.com/spacingmind/smind/commit/79c4f45cc3cb3d84bed75b4cdbde2a50a3b71a27))
* **mcp:** leaner orchestration surface and a Code Mode kill switch ([#1224](https://github.com/spacingmind/smind/issues/1224)) ([#1253](https://github.com/spacingmind/smind/issues/1253)) ([e121f6b](https://github.com/spacingmind/smind/commit/e121f6ba704ef97d510417e2cfd79fe204cb099d))
* **mobile:** show the git approval rule on the permission card ([#1190](https://github.com/spacingmind/smind/issues/1190)) ([29e4e60](https://github.com/spacingmind/smind/commit/29e4e60bed1607d766a560d3f6d7c880b1f4a09f))
* **net:** connectivity state, network failure kind and outage notices ([#1387](https://github.com/spacingmind/smind/issues/1387)) ([#1409](https://github.com/spacingmind/smind/issues/1409)) ([115d1c6](https://github.com/spacingmind/smind/commit/115d1c66cf098fda1ffa74972f46e3cdadabc18e))
* **net:** relay, fleet and client reconnect with backoff ([#1271](https://github.com/spacingmind/smind/issues/1271)) ([#1290](https://github.com/spacingmind/smind/issues/1290)) ([daf07ab](https://github.com/spacingmind/smind/commit/daf07ab8c0e674517c411a1d3d5eb11d1b119f27))
* **orchestration:** per-seat quota headroom block and task_new profile auto ([#1430](https://github.com/spacingmind/smind/issues/1430)) ([#1449](https://github.com/spacingmind/smind/issues/1449)) ([a6ecafd](https://github.com/spacingmind/smind/commit/a6ecafd32e75a9243bab5844ad01f6d6850445bd))
* **permissions:** allow benign flags on the task-branch push ([#1344](https://github.com/spacingmind/smind/issues/1344)) ([#1404](https://github.com/spacingmind/smind/issues/1404)) ([94680e7](https://github.com/spacingmind/smind/commit/94680e7855872da4d8cc3c86cd500105c7f3aa5e))
* **permissions:** onboarding permission scopes write the workspace policy ([#1335](https://github.com/spacingmind/smind/issues/1335)) ([#1345](https://github.com/spacingmind/smind/issues/1345)) ([e524600](https://github.com/spacingmind/smind/commit/e5246004ee39e0af8ab0ea69638f8e45fc34d055))
* **permissions:** resolve bare and HEAD git push to the task branch ([#1344](https://github.com/spacingmind/smind/issues/1344)) ([#1348](https://github.com/spacingmind/smind/issues/1348)) ([b720d1c](https://github.com/spacingmind/smind/commit/b720d1c2e027624e2e9e6df4de61a4905ce1d805))
* **permissions:** Supervised and Steward Mode per workspace with presets ([#1334](https://github.com/spacingmind/smind/issues/1334)) ([#1337](https://github.com/spacingmind/smind/issues/1337)) ([387b79e](https://github.com/spacingmind/smind/commit/387b79e72d1b345b218db17463cd120e43748e94))
* **plugin-examples:** orchestration pack for the Managed preset ([#1352](https://github.com/spacingmind/smind/issues/1352)) ([#1359](https://github.com/spacingmind/smind/issues/1359)) ([a8e4179](https://github.com/spacingmind/smind/commit/a8e41790a43190f1a459793318614d674caa5407))
* **plugins:** add the playbooks data-only example plugin ([#1454](https://github.com/spacingmind/smind/issues/1454)) ([#1455](https://github.com/spacingmind/smind/issues/1455)) ([1d71b8b](https://github.com/spacingmind/smind/commit/1d71b8bb082ef53847cd275087bd9afdbc931270))
* **profiles:** evaluate seat briefs by model tier ([#1327](https://github.com/spacingmind/smind/issues/1327)) ([25315a9](https://github.com/spacingmind/smind/commit/25315a95044f140f5bacc96d50b8ea3dd2b90b51))
* **runs:** archive guard, validated-head enqueue action, open-decision merge blocker ([#1405](https://github.com/spacingmind/smind/issues/1405)) ([#1407](https://github.com/spacingmind/smind/issues/1407)) ([e0fc0d4](https://github.com/spacingmind/smind/commit/e0fc0d45027a8ea8cd6633f88d1ac9d5361986e8))
* **runs:** recover after host sleep/wake — reconcile runs ([#1244](https://github.com/spacingmind/smind/issues/1244)) ([#1245](https://github.com/spacingmind/smind/issues/1245)) ([87ad76b](https://github.com/spacingmind/smind/commit/87ad76b0a126bb5d605a37f01a62ef87859d3d8d))
* **runs:** resource meter line on each chat wake-up ([#1122](https://github.com/spacingmind/smind/issues/1122)) ([#1323](https://github.com/spacingmind/smind/issues/1323)) ([3042060](https://github.com/spacingmind/smind/commit/30420603ee08963c0ecb83d4fd07725ce4771732))
* **runs:** run health CLI, RPC and MCP tool ([#1351](https://github.com/spacingmind/smind/issues/1351)) ([#1364](https://github.com/spacingmind/smind/issues/1364)) ([e581bee](https://github.com/spacingmind/smind/commit/e581bee0366add979cf0ebee4ba27486c0c2db56))
* **runs:** supervisor duties as code - archive guard, validated-head enqueue action, open-decision merge blocker ([#1405](https://github.com/spacingmind/smind/issues/1405)) ([#1408](https://github.com/spacingmind/smind/issues/1408)) ([2d32d45](https://github.com/spacingmind/smind/commit/2d32d45733046e49a6663182e36a22ff8cf48daf))
* seed new task chats with bounded handoff context ([#1437](https://github.com/spacingmind/smind/issues/1437)) ([f51157f](https://github.com/spacingmind/smind/commit/f51157f885174c0c9b9328eac6faa2918c023ac8))
* **trace:** structured tracing for runs and tool calls ([#1152](https://github.com/spacingmind/smind/issues/1152)) ([#1347](https://github.com/spacingmind/smind/issues/1347)) ([afb3198](https://github.com/spacingmind/smind/commit/afb319882739bd7ddd01277d13f60c3acf86f7d1))
* **ui:** add reduced motion and high contrast appearance settings ([#1161](https://github.com/spacingmind/smind/issues/1161)) ([#1192](https://github.com/spacingmind/smind/issues/1192)) ([8274645](https://github.com/spacingmind/smind/commit/82746458abee0bdba7e89649655e54b83104dc97))
* **ui:** add the Agents tab monitoring panel ([#1129](https://github.com/spacingmind/smind/issues/1129)) ([#1187](https://github.com/spacingmind/smind/issues/1187)) ([96eb2bb](https://github.com/spacingmind/smind/commit/96eb2bb9df3d1d345e8fcb52364919883e8f795f))
* **ui:** bundle composer provider switch, validation verdicts and live child events ([d4ccc8d](https://github.com/spacingmind/smind/commit/d4ccc8d9cc1b0a859c2748e86363dc4cb07da7ca))
* **ui:** choose an accent colour ([#1156](https://github.com/spacingmind/smind/issues/1156)) ([#1189](https://github.com/spacingmind/smind/issues/1189)) ([b581ac0](https://github.com/spacingmind/smind/commit/b581ac0a292c130b93024ab0a77d2378c42cc4d7))
* **ui:** export a chat as one HTML page ([#1188](https://github.com/spacingmind/smind/issues/1188)) ([d4cf2b4](https://github.com/spacingmind/smind/commit/d4cf2b43c8fd70ad21a8cab7ae0d391b577f2f28))
* **ui:** files and changes in one right-side panel ([#1222](https://github.com/spacingmind/smind/issues/1222)) ([#1227](https://github.com/spacingmind/smind/issues/1227)) ([a31dec1](https://github.com/spacingmind/smind/commit/a31dec1783c88c0bad147eb37791ff3630e6069a))
* **ui:** show child and work tracks above the composer ([#1127](https://github.com/spacingmind/smind/issues/1127)) ([#1198](https://github.com/spacingmind/smind/issues/1198)) ([fc90f37](https://github.com/spacingmind/smind/commit/fc90f37702c46cabc4a0e8cb490ce6e044caf054))
* **ui:** show validation verdicts on the task and PR ([#1174](https://github.com/spacingmind/smind/issues/1174)) ([051e831](https://github.com/spacingmind/smind/commit/051e8314e5c5f6e3a6c05edec507a96d916a7d12))
* **ui:** switch the provider for a chat's next turn ([#1146](https://github.com/spacingmind/smind/issues/1146)) ([7a8cd46](https://github.com/spacingmind/smind/commit/7a8cd46062687c0a3486fc955a2871b96a745f2d))
* **ui:** task relations and an issue-centred view ([#1175](https://github.com/spacingmind/smind/issues/1175)) ([#1303](https://github.com/spacingmind/smind/issues/1303)) ([afe1763](https://github.com/spacingmind/smind/commit/afe17631269e9d9332c11c301a98c9ca1a647e8b))
* **usage:** plan usage from provider CLIs without reading secrets ([#1222](https://github.com/spacingmind/smind/issues/1222)) ([#1233](https://github.com/spacingmind/smind/issues/1233)) ([251f34b](https://github.com/spacingmind/smind/commit/251f34bd4f9ecf0d35478c7121a3af9f26e3f279))
* **validation:** choose validator profile per validation ([#1134](https://github.com/spacingmind/smind/issues/1134)) ([#1165](https://github.com/spacingmind/smind/issues/1165)) ([81e71f4](https://github.com/spacingmind/smind/commit/81e71f4b92edc2774566d20de3740b2472ff6ad0))
* **validation:** contract-driven mutation runner ([#1248](https://github.com/spacingmind/smind/issues/1248)) ([#1249](https://github.com/spacingmind/smind/issues/1249)) ([0bb4d4b](https://github.com/spacingmind/smind/commit/0bb4d4bd2ccd57cfca6842131ca362f023254457))
* **validation:** judge what CI cannot, once per final head ([#1193](https://github.com/spacingmind/smind/issues/1193)) ([#1195](https://github.com/spacingmind/smind/issues/1195)) ([73b74b6](https://github.com/spacingmind/smind/commit/73b74b6d1fb9508c5a0c6954a5a757d438609e45))
* **validation:** requester follows its validator and hears the verdict ([#1341](https://github.com/spacingmind/smind/issues/1341)) ([#1343](https://github.com/spacingmind/smind/issues/1343)) ([308510d](https://github.com/spacingmind/smind/commit/308510de1773bdb34623a1b6fb066e74d89e0ac7))
* watch a PR with github.pr signal, inbox items and opt-in follow-up ([#1385](https://github.com/spacingmind/smind/issues/1385)) ([#1395](https://github.com/spacingmind/smind/issues/1395)) ([cc70248](https://github.com/spacingmind/smind/commit/cc70248ff09e0f12784cd94b6f481254657339f5))
* **web:** task budgets opt-in, Related pills + panel, right-panel resize handle ([#1355](https://github.com/spacingmind/smind/issues/1355) items 7, 8, 9) ([#1363](https://github.com/spacingmind/smind/issues/1363)) ([f926fc6](https://github.com/spacingmind/smind/commit/f926fc6c55ff00ee894596a4b876a838fe84b147))
* **workspace:** per-workspace run-start policy with data-class floor ([#1137](https://github.com/spacingmind/smind/issues/1137)) ([#1166](https://github.com/spacingmind/smind/issues/1166)) ([dac5cd2](https://github.com/spacingmind/smind/commit/dac5cd2f34a2b2f111d5a355eb72aec32d7aa5af))
* **workspace:** support tasks without git worktrees ([#1132](https://github.com/spacingmind/smind/issues/1132)) ([2b7f376](https://github.com/spacingmind/smind/commit/2b7f3767c6e0778db30555764252adce334a25ff))
* **wsapi:** authorize supervisor follow-ups to existing lead chats ([#1203](https://github.com/spacingmind/smind/issues/1203)) ([#1205](https://github.com/spacingmind/smind/issues/1205)) ([a84fbaf](https://github.com/spacingmind/smind/commit/a84fbaf3d663a0798af1207311aae19db1cd63ba))
* **wsmode:** model-backed Steward Mode approver judging against task brief ([#1338](https://github.com/spacingmind/smind/issues/1338)) ([#1399](https://github.com/spacingmind/smind/issues/1399)) ([37982ef](https://github.com/spacingmind/smind/commit/37982efa66cdba56440ee0c9d64da873b7eb0431))
* **wsmode:** steward skip reasons in the audit, policy test and inbox ([#1349](https://github.com/spacingmind/smind/issues/1349)) ([#1440](https://github.com/spacingmind/smind/issues/1440)) ([3097463](https://github.com/spacingmind/smind/commit/3097463871f1201d6e73b8a842ba6d702955b5fc))


### Bug Fixes

* **agent:** antigravity MCP tool names reach the policy engine ([#1403](https://github.com/spacingmind/smind/issues/1403)) ([#1406](https://github.com/spacingmind/smind/issues/1406)) ([fc18861](https://github.com/spacingmind/smind/commit/fc1886138a198e819d946e9f9584441a2bfa7e7c))
* **agent:** preserve full ACP commands for OpenCode policy ([#1332](https://github.com/spacingmind/smind/issues/1332)) ([#1333](https://github.com/spacingmind/smind/issues/1333)) ([980cfea](https://github.com/spacingmind/smind/commit/980cfeaefaf08f9be3c175198827ff2f29b70be8))
* **ci:** add heavyRead crash policy, guard remaining e2e frame listeners ([#1389](https://github.com/spacingmind/smind/issues/1389)) ([#1398](https://github.com/spacingmind/smind/issues/1398)) ([68eb5dd](https://github.com/spacingmind/smind/commit/68eb5dde70817cd63cb76d16a135d8bdea76da22))
* **ci:** repo-wide guard tests always run; git-audit rows and tier marks for the mutation runner ([#1261](https://github.com/spacingmind/smind/issues/1261)) ([#1262](https://github.com/spacingmind/smind/issues/1262)) ([7183572](https://github.com/spacingmind/smind/commit/71835728f724c07bec10fb1887248ce4ee809ac1))
* **cli:** task send accepts flags after the positional arguments ([#1212](https://github.com/spacingmind/smind/issues/1212)) ([#1289](https://github.com/spacingmind/smind/issues/1289)) ([e7eb722](https://github.com/spacingmind/smind/commit/e7eb72298413e151a5918ed45a4c92edd45cd18a))
* **config:** keep restart-only changes pending and serialise reloads ([#1247](https://github.com/spacingmind/smind/issues/1247)) ([#1250](https://github.com/spacingmind/smind/issues/1250)) ([bc087a8](https://github.com/spacingmind/smind/commit/bc087a8caab00a2f82c3805e00aefaa31fa3b834))
* **crash:** contain the wsapi.hostWatch ticker ([#1459](https://github.com/spacingmind/smind/issues/1459)) ([#1469](https://github.com/spacingmind/smind/issues/1469)) ([31d584e](https://github.com/spacingmind/smind/commit/31d584ec01f9f8d1d8256ce90bafc6badd66df4c))
* **desktop:** GitHub state from the connected host and a cleaner title bar ([#1222](https://github.com/spacingmind/smind/issues/1222)) ([#1226](https://github.com/spacingmind/smind/issues/1226)) ([4943c4a](https://github.com/spacingmind/smind/commit/4943c4aa2da212c237da08bdab969d607050d0fa))
* **docs-site:** fix home logo link navigation and hide Cloudflare AI Search branding ([#1450](https://github.com/spacingmind/smind/issues/1450)) ([f80088a](https://github.com/spacingmind/smind/commit/f80088aaf0da628dc321ebe26413117462c2818c))
* **docs:** improve missing-page recovery and mobile menu scrolling ([#1103](https://github.com/spacingmind/smind/issues/1103)) ([81799de](https://github.com/spacingmind/smind/commit/81799deb2713840196e86540f542bdfb2e0fcfd7))
* **inbox:** cache derive, dedupe review work, skip unsubscribed derive ([#1375](https://github.com/spacingmind/smind/issues/1375)) ([#1388](https://github.com/spacingmind/smind/issues/1388)) ([bdaa5ab](https://github.com/spacingmind/smind/commit/bdaa5ab9ccda2385732b9041d4453d30ceb6ddc9))
* **learning:** budget window in UTC and cost-weighted token budget ([#1308](https://github.com/spacingmind/smind/issues/1308)) ([#1339](https://github.com/spacingmind/smind/issues/1339)) ([27ff692](https://github.com/spacingmind/smind/commit/27ff692265642b6caaf10adc0247d91caaaafb99))
* **line-stop:** rebuild line stop PR and satisfy CI invariants ([#1432](https://github.com/spacingmind/smind/issues/1432)) ([#1462](https://github.com/spacingmind/smind/issues/1462)) ([e466273](https://github.com/spacingmind/smind/commit/e4662734bc93f99a3961d97f25ab440893ceaeb4))
* **opencode:** apply v2 permission ask rules for conformance ([#1108](https://github.com/spacingmind/smind/issues/1108)) ([b2f79fe](https://github.com/spacingmind/smind/commit/b2f79fe587a79241032ef3047908cda2278d82c3)), closes [#1100](https://github.com/spacingmind/smind/issues/1100)
* **permissions:** auto-accept never leaves the task worktree ([#1259](https://github.com/spacingmind/smind/issues/1259)) ([#1263](https://github.com/spacingmind/smind/issues/1263)) ([e722c9b](https://github.com/spacingmind/smind/commit/e722c9bdbb6d6dec009db3ce48f7c0594512ccea))
* **permissions:** report expiry as a timeout, notify the Human, let leads push their own branch ([#1206](https://github.com/spacingmind/smind/issues/1206)) ([#1232](https://github.com/spacingmind/smind/issues/1232)) ([bb328a9](https://github.com/spacingmind/smind/commit/bb328a92aa3b7c66af09034a421ff05cb24e1093))
* **permpolicy:** classify redirects as fd-dup, /dev/null or file ([#1320](https://github.com/spacingmind/smind/issues/1320)) ([#1324](https://github.com/spacingmind/smind/issues/1324)) ([70c2726](https://github.com/spacingmind/smind/commit/70c2726dc807c5eff6c3acba60206771b9e9064f))
* **permpolicy:** exempt own scratch dir from install-state floor ([#1314](https://github.com/spacingmind/smind/issues/1314)) ([#1330](https://github.com/spacingmind/smind/issues/1330)) ([25d526f](https://github.com/spacingmind/smind/commit/25d526f7301284f691af6607b992f77b67415eff))
* **permpolicy:** perl and sed script arguments are not filesystem paths ([#1238](https://github.com/spacingmind/smind/issues/1238)) ([#1270](https://github.com/spacingmind/smind/issues/1270)) ([5ca5e6f](https://github.com/spacingmind/smind/commit/5ca5e6fa1a8138986e1b04b9923e7a0831df8670))
* **policy:** expand read-only globs within task worktrees ([#1400](https://github.com/spacingmind/smind/issues/1400)) ([b28d988](https://github.com/spacingmind/smind/commit/b28d988273595f33336aab2cb6e3983328b650f0))
* **policy:** match seats by role and extract ACP permission commands ([#1310](https://github.com/spacingmind/smind/issues/1310)) ([#1312](https://github.com/spacingmind/smind/issues/1312)) ([1864676](https://github.com/spacingmind/smind/commit/186467606b6646802ee7a477d8251da04b384925))
* **relay:** pair desktops through native gRPC relays on 443 ([#1136](https://github.com/spacingmind/smind/issues/1136)) ([9e393bc](https://github.com/spacingmind/smind/commit/9e393bc1792d7b8527acdddd49c44ac00c45bf75))
* **runs:** a one-off permission mode does not stick to later daemon deliveries ([#1231](https://github.com/spacingmind/smind/issues/1231)) ([#1236](https://github.com/spacingmind/smind/issues/1236)) ([b28fdc3](https://github.com/spacingmind/smind/commit/b28fdc38dbaaa9a910b48d97f39fb50d19db6049))
* **runs:** classify network outages and surface connectivity state (v2) ([#1402](https://github.com/spacingmind/smind/issues/1402)) ([c093ceb](https://github.com/spacingmind/smind/commit/c093ceb80db6b55150dbdfaf4ea304183386f9bd))
* **runs:** classify quota stops and notify the follower (E4, [#1208](https://github.com/spacingmind/smind/issues/1208)) ([#1321](https://github.com/spacingmind/smind/issues/1321)) ([8824815](https://github.com/spacingmind/smind/commit/88248154261d7f17476536c3bd231acfb0b97a91))
* **runs:** follow handover after the reply chat is archived ([48c7d3c](https://github.com/spacingmind/smind/commit/48c7d3c024c38ffab9509a09f9ccf745c2f60cdb))
* **runs:** keep daemon stop reason when done event races ([#1368](https://github.com/spacingmind/smind/issues/1368)) ([#1378](https://github.com/spacingmind/smind/issues/1378)) ([c5b100b](https://github.com/spacingmind/smind/commit/c5b100bbb77c2cd2c239b7814c9562fb666d7e34))
* **runs:** keep events queued while parent providers are unavailable ([4c7622c](https://github.com/spacingmind/smind/commit/4c7622c1912349c8754e44d67063fda2b388c660))
* **runs:** retain child wakes and follow parent chat handovers ([73c666f](https://github.com/spacingmind/smind/commit/73c666fd707f1d2401c5f73a61925b78770db3a9))
* **serve:** start the reconcile goroutine via crash.Go ([#1305](https://github.com/spacingmind/smind/issues/1305)) ([#1306](https://github.com/spacingmind/smind/issues/1306)) ([bc36e81](https://github.com/spacingmind/smind/commit/bc36e8154663b34a4e726fe6335aaf6127aeec65))
* **taskrunner:** ask for host-touching installs in every mode ([#1381](https://github.com/spacingmind/smind/issues/1381)) ([#1382](https://github.com/spacingmind/smind/issues/1382)) ([1fc7b6b](https://github.com/spacingmind/smind/commit/1fc7b6b0a7e59b888c236591bd366224dc17552d))
* **taskrunner:** ask when rawInput carries conflicting command keys ([#1313](https://github.com/spacingmind/smind/issues/1313)) ([#1428](https://github.com/spacingmind/smind/issues/1428)) ([873de0d](https://github.com/spacingmind/smind/commit/873de0d3f9766eb59ed37ad018e8aa216e25cbb9))
* **taskrunner:** carry existing-file facts in permission detail ([#1184](https://github.com/spacingmind/smind/issues/1184)) ([b621fc9](https://github.com/spacingmind/smind/commit/b621fc9fe5d2cba84e77219739c82efd2e61b5d5))
* **tasks:** count no_progress from repeat streak start ([#1267](https://github.com/spacingmind/smind/issues/1267)) ([#1279](https://github.com/spacingmind/smind/issues/1279)) ([c64825e](https://github.com/spacingmind/smind/commit/c64825e5f523c4da0fe8569e9b44cf02a5b13521))
* **tasks:** tell busy-waiting and waiting-for-decision from progress ([#1210](https://github.com/spacingmind/smind/issues/1210)) ([#1257](https://github.com/spacingmind/smind/issues/1257)) ([75041e8](https://github.com/spacingmind/smind/commit/75041e8e38b19d2ed8cc8db3936ac4faf8085605))
* ten stability items across runs, taskrunner, browser and web ([#1376](https://github.com/spacingmind/smind/issues/1376)) ([#1397](https://github.com/spacingmind/smind/issues/1397)) ([7db13b8](https://github.com/spacingmind/smind/commit/7db13b8566feae2befaa5fad4b5092b6ce0fdac6))
* **tests:** isolate task worktrees from user homes ([#1164](https://github.com/spacingmind/smind/issues/1164)) ([#1173](https://github.com/spacingmind/smind/issues/1173)) ([37b9e5f](https://github.com/spacingmind/smind/commit/37b9e5f3bfdaf2bfb2316b2ef02bc5f711e4db56))
* **ui:** a11y fixes for tabs, collapse toggle, and task heading ([2062b78](https://github.com/spacingmind/smind/commit/2062b7846d48feb092cc6b8ca523fbbe3871bfc2)), closes [#1176](https://github.com/spacingmind/smind/issues/1176) [#1177](https://github.com/spacingmind/smind/issues/1177) [#1179](https://github.com/spacingmind/smind/issues/1179)
* **ui:** allow gated provider staging and harden 1146 capture ([f66f9ab](https://github.com/spacingmind/smind/commit/f66f9ab1aac6f06f60f4c962ab78ffa47e992368))
* **ui:** allow staging gated provider switch and capture real refusal ([48078bf](https://github.com/spacingmind/smind/commit/48078bf3770e2b78e0d74fd04829b71750a3aa02))
* **ui:** composer icon centring, toolbar gap, picker-driven provider switch ([#1355](https://github.com/spacingmind/smind/issues/1355) items 1, 2, 3, 10) ([#1360](https://github.com/spacingmind/smind/issues/1360)) ([4cff00d](https://github.com/spacingmind/smind/commit/4cff00d228ce4990ab186c675f0e63d799a194e3))
* **ui:** composer spacing, whole send icon, tracks below and parent link above ([#1221](https://github.com/spacingmind/smind/issues/1221)) ([0ae0d78](https://github.com/spacingmind/smind/commit/0ae0d789c65918c36eecdd7b905e1264ed5abe0e))
* **ui:** diff view requests each file's task.fileDiff once per file list ([#1357](https://github.com/spacingmind/smind/issues/1357)) ([#1361](https://github.com/spacingmind/smind/issues/1361)) ([e89e4b1](https://github.com/spacingmind/smind/commit/e89e4b1bf913340dea4507b0e3bb4f1184f239b0))
* **ui:** improve dark-mode contrast for diff insertion stats ([#1185](https://github.com/spacingmind/smind/issues/1185)) ([4e18c2e](https://github.com/spacingmind/smind/commit/4e18c2e00b49941aa9122565e45a126c886101be))
* **ui:** keep tab close inside role=tab and fix reorder hit lookup ([d988944](https://github.com/spacingmind/smind/commit/d988944d1aa800df5ecf4d1474676f2b4c293010))
* **ui:** keep tab drag opacity on trigger for e2e ([b14e6c7](https://github.com/spacingmind/smind/commit/b14e6c70f3c8a076babc501377c216e3d4db54cf))
* **ui:** move tab affordances out of tab role for a11y ([6ccb4f3](https://github.com/spacingmind/smind/commit/6ccb4f369599fb44e67edf581915329ef8d6a91f))
* **ui:** restore drag-to-split activator ref on tab trigger ([e6c29fd](https://github.com/spacingmind/smind/commit/e6c29fd55a4e28b602531a979d9a028df144c4a5))
* **ui:** restore tab affordance reveal and reorder wiring test ([7a95fed](https://github.com/spacingmind/smind/commit/7a95fedc8538e44eabb04286bd8ed2b47aa60aab))
* **ui:** show next-turn switch banner at 390px and capture real error flow ([7caadc0](https://github.com/spacingmind/smind/commit/7caadc0f8ed3c962506afb6b67a06c739e080ae6))
* **ui:** show waiting-for-approval status in task hover card ([fdba529](https://github.com/spacingmind/smind/commit/fdba529349340f1dd72ed16ff4fdbd016389d54d)), closes [#1180](https://github.com/spacingmind/smind/issues/1180)
* **ui:** UAT leftovers A-14, A-15, B-11 ([#1077](https://github.com/spacingmind/smind/issues/1077)) ([#1112](https://github.com/spacingmind/smind/issues/1112)) ([257b98b](https://github.com/spacingmind/smind/commit/257b98b37a9c6c3da390464cad0ee1eb08523e29))
* **ui:** verify automations and PDF browser journeys ([#1172](https://github.com/spacingmind/smind/issues/1172)) ([7d88958](https://github.com/spacingmind/smind/commit/7d8895858b7db785ef4504741e4fbfec09f6f86f))
* **validation:** close a validation interrupted by a daemon restart ([#1204](https://github.com/spacingmind/smind/issues/1204)) ([#1223](https://github.com/spacingmind/smind/issues/1223)) ([f865538](https://github.com/spacingmind/smind/commit/f86553804ce10bf7cf8b5d9906167b926d65a4b0))
* **validation:** contract submit rejects mutations and test commands the runner cannot run ([#1265](https://github.com/spacingmind/smind/issues/1265)) ([#1266](https://github.com/spacingmind/smind/issues/1266)) ([92b4bbb](https://github.com/spacingmind/smind/commit/92b4bbba18800a8dac980581470c4fe7e909ea72))
* **validation:** mutation runner runs only declared tests, from the stored contract, and never touches dirty files ([#1254](https://github.com/spacingmind/smind/issues/1254)) ([#1255](https://github.com/spacingmind/smind/issues/1255)) ([2ac2429](https://github.com/spacingmind/smind/commit/2ac242930367f0f240093964790fae158366a0af))
* **validation:** refresh PR CI state before the gate and treat an empty rollup as none ([#1264](https://github.com/spacingmind/smind/issues/1264)) ([#1268](https://github.com/spacingmind/smind/issues/1268)) ([673dc52](https://github.com/spacingmind/smind/commit/673dc5217729f4652f6b3bee6e7dc007d751bade))
* **web:** bind e2e frame servers to loopback ([#1389](https://github.com/spacingmind/smind/issues/1389)) ([#1390](https://github.com/spacingmind/smind/issues/1390)) ([24eaadb](https://github.com/spacingmind/smind/commit/24eaadbe164912fb43f744a4efe95c3e4eb6693b))
* **web:** bind the frames vite server to loopback ([#1366](https://github.com/spacingmind/smind/issues/1366)) ([c5ec5e6](https://github.com/spacingmind/smind/commit/c5ec5e64cc9e427ecd91f103a0ba6c917fe4df82))
* **web:** bound chat history backfill and drop the attention log storm ([#1371](https://github.com/spacingmind/smind/issues/1371)) ([#1383](https://github.com/spacingmind/smind/issues/1383)) ([dbb2308](https://github.com/spacingmind/smind/commit/dbb2308f50d56a6a5e3549c1e0ffb87a114607d6))
* **web:** diff/file views stop fanning out per-file RPCs and cross-task writes ([#1372](https://github.com/spacingmind/smind/issues/1372)) ([#1386](https://github.com/spacingmind/smind/issues/1386)) ([78bd7ac](https://github.com/spacingmind/smind/commit/78bd7ac8d1b327bf4d41a587e212015b299dfc7f))
* **web:** hosted app never misses a revoke right after mount ([#1369](https://github.com/spacingmind/smind/issues/1369)) ([#1392](https://github.com/spacingmind/smind/issues/1392)) ([9beec4d](https://github.com/spacingmind/smind/commit/9beec4d82165e119fa5053ca92733889fffec259))
* **web:** keep app visible behind reconnect status ([#1082](https://github.com/spacingmind/smind/issues/1082)) ([#1111](https://github.com/spacingmind/smind/issues/1111)) ([8cd7114](https://github.com/spacingmind/smind/commit/8cd7114673f3677f439eb828d793d537098306a2))
* **web:** new-task dialog width, sidebar New workspace, hosts-only popover ([#1379](https://github.com/spacingmind/smind/issues/1379)) ([315b822](https://github.com/spacingmind/smind/commit/315b82235f0d5104bbbd3333471ded683cac2c66))
* **web:** no-hardcoded-colors guard ignores issue references in comments ([#1291](https://github.com/spacingmind/smind/issues/1291)) ([#1292](https://github.com/spacingmind/smind/issues/1292)) ([5aac44c](https://github.com/spacingmind/smind/commit/5aac44c2be04e7a43c3f47651578310fbb7079f2))
* **web:** onboarding permission-scope UI nits ([#1346](https://github.com/spacingmind/smind/issues/1346)) ([#1353](https://github.com/spacingmind/smind/issues/1353)) ([289b59d](https://github.com/spacingmind/smind/commit/289b59d0cbe710663dc056ec270c1a344a9195ec))
* **web:** scope event-driven refetches to the shown task ([#1370](https://github.com/spacingmind/smind/issues/1370)) ([#1377](https://github.com/spacingmind/smind/issues/1377)) ([ebf3a50](https://github.com/spacingmind/smind/commit/ebf3a50b56f165b6de390acb239dfaf354ad83f1))
* **web:** section heading for a lone Steward decision card ([#1340](https://github.com/spacingmind/smind/issues/1340)) ([#1354](https://github.com/spacingmind/smind/issues/1354)) ([d87cb10](https://github.com/spacingmind/smind/commit/d87cb100f8bfd4249ddff972061464896ca54ec0))
* **wsapi:** F4 window edge publishes provider.updated ([#1070](https://github.com/spacingmind/smind/issues/1070)) ([#1144](https://github.com/spacingmind/smind/issues/1144)) ([74251ee](https://github.com/spacingmind/smind/commit/74251ee3f6150f0d6e79396132f3fbdebcfd9500))
* **wsapi:** per-connection caps and bounded attach queues ([#1374](https://github.com/spacingmind/smind/issues/1374)) ([#1394](https://github.com/spacingmind/smind/issues/1394)) ([13e9443](https://github.com/spacingmind/smind/commit/13e9443c2e3c3b1339c0eeec11a84cd1ef7a934a))


### Performance Improvements

* **git:** config scan cache, shared snapshots, request ctx, singleflight ([#1373](https://github.com/spacingmind/smind/issues/1373)) ([#1384](https://github.com/spacingmind/smind/issues/1384)) ([de486b1](https://github.com/spacingmind/smind/commit/de486b1862c3b5e402a27967e8e6f38bf449328e))

## [0.24.0](https://github.com/spacingmind/smind/compare/v0.23.0...v0.24.0) (2026-12-02)


### ⚠ Behaviour changes to know before upgrading

* **Plugin providers use `<plugin>/<provider>` ids.** A plugin can contribute ACP providers. The registered id is `<plugin>/<provider>` (for example `hello-provider/echo`). The plugin ids `smind` and `plugin` are reserved, so a plugin cannot take a prefix smind already uses. There is no shim that accepts an id without the plugin name (#1071).
* **Gateway provider instances no longer inherit `auto`** (#1092). An instance's permission mode comes from its own resolved settings, never the daemon environment: an explicit `auto` is refused, an inherited `auto` runs as `acceptEdits` with a note in the transcript, and only the human-only per-instance `allowGatewayAuto` opt-in restores it.
* **The Tailscale listener is opt-in and serves the login token to tailnet peers when no password is set** (#1085). Turning on Settings → Daemon → Tailscale binds a listener on the tailnet IP only. Without a password, any device on your tailnet that reaches it can get the daemon token; set a password (`smind set-password` or the same screen) if your tailnet is shared. Setting a password live ends existing sessions.
* **New:** steer a running turn, undo a turn's file changes, per-profile limits and handoff (#1097); the `grok-native` provider (#1099); one `relay://` URL to connect a client (#1094); the browser host in the desktop app (macOS/Linux; Windows stays refused) (#1098).


### Features

* **daemon:** add grok-native headless task execution ([#1099](https://github.com/spacingmind/smind/issues/1099)) ([c095a0f](https://github.com/spacingmind/smind/commit/c095a0ff6e4fc385162ef8d3f65848c7d583b8b2))
* **desktop:** native app menu state and the desktop browser host ([#1098](https://github.com/spacingmind/smind/issues/1098)) ([f8d8532](https://github.com/spacingmind/smind/commit/f8d8532a533c848b94983c58edd72d393db0c857))
* **orchestration:** steer a running turn, per-turn file undo, per-profile limits and handoff ([#1097](https://github.com/spacingmind/smind/issues/1097)) ([24627f3](https://github.com/spacingmind/smind/commit/24627f38e6541908763b47856dba77a9ea92bbb5))
* **plugins:** finish security and plugins batch ([#1101](https://github.com/spacingmind/smind/issues/1101)) ([9881cd3](https://github.com/spacingmind/smind/commit/9881cd311f0fb4705193738ffca9d34536788d15))
* **relay:** connect with one relay:// URL ([#1094](https://github.com/spacingmind/smind/issues/1094)) ([b3d681b](https://github.com/spacingmind/smind/commit/b3d681b12049b8308bdf85e3882dfd891974bb6f))
* Tailscale support in Settings → Daemon (per-host tailnet listener) ([#1085](https://github.com/spacingmind/smind/issues/1085)) ([e7087dd](https://github.com/spacingmind/smind/commit/e7087dda8c8bf6a92a14b9141446b962ac150675))
* **web:** rework Settings → Providers (drill-down list, one action per state) ([#1086](https://github.com/spacingmind/smind/issues/1086)) ([1cbbc56](https://github.com/spacingmind/smind/commit/1cbbc56a4098f1e3d066e571682937cdadce7c31))


### Bug Fixes

* **web:** provider logos, one status line, one back, model select size ([#1092](https://github.com/spacingmind/smind/issues/1092)) ([21a300f](https://github.com/spacingmind/smind/commit/21a300f7fb8b98e7ba50558f824de84db993bd26))

## [0.23.0](https://github.com/spacingmind/smind/compare/v0.22.0...v0.23.0) (2026-12-01)

### ⚠ Behaviour changes to know before upgrading

* **New UI foundation.** The web and desktop UI now render on Astryx (ADR-0064); `radix-ui` and `class-variance-authority` are gone. Screens keep their layout and behaviour, but colours, focus rings and overlays look slightly different. Report anything that regressed.
* **The hosted demo is gone.** `app.spacingmind.com` now serves the real web client (pair a browser from Settings → Daemon → "Pair a web browser", or `smind relay offer --web`); it talks to your own daemon through your relay, end-to-end encrypted. The old demo build and its deploy were removed (#1020).
* **Daemon-initiated git runs without repository hooks, filters or credential helpers** (#1004, #996). Commands you click in the UI still run your hooks; git that smind runs on its own (status, diff, archive, clone) does not.
* **An interrupted run that may have changed things is no longer resumed automatically** after a daemon restart (#1023): the chat waits for your next message.
* **`smind config set|unset` is refused inside agent runs for every key** (ADR-0062); config changes are human-only and local-only.
* **New:** `worktrees.root` (`smind config set worktrees.root <path>`) puts new task worktrees on another disk; existing worktrees stay where they are (#1078). Folders without git are valid workspaces and run tasks in place (#1019).



### Features

* a folder without git is a valid workspace; tasks run in place (ADR-0063 slice 1) ([#1019](https://github.com/spacingmind/smind/issues/1019)) ([a0ad9fc](https://github.com/spacingmind/smind/commit/a0ad9fcca562230faad457c2bef4c27ec35b2fd3))
* **daemon:** config.get and config.set, human-only, direct-local-only, allowlisted, audited (ADR-0062, B4a) ([#991](https://github.com/spacingmind/smind/issues/991)) ([beb231b](https://github.com/spacingmind/smind/commit/beb231b683128e6942e0863b103ad3d7b6ecdac1))
* **gitsafe,workspace:** daemon-initiated git runs stripped (hooks, filters, merge drivers, credential helpers); human-initiated keeps the repo's hooks (P0) ([#1004](https://github.com/spacingmind/smind/issues/1004)) ([d52f33c](https://github.com/spacingmind/smind/commit/d52f33c95144fe3218f8e7507ec4338edb21f006))
* **history,wsapi,web:** create-project C5 From a past session (session.projects + Add project) ([#1040](https://github.com/spacingmind/smind/issues/1040)) ([febd7c7](https://github.com/spacingmind/smind/commit/febd7c7e533fc0771d81d0e0be4f9e6db7e45009))
* **mobile:** know folders without git and in-place tasks (ADR-0063 follow-up) ([#1025](https://github.com/spacingmind/smind/issues/1025)) ([113c73b](https://github.com/spacingmind/smind/commit/113c73b59b824f9a9d2f3f4ff72fd79d6fd36f67))
* **profiles:** role-pack sync in the app: check/apply RPCs, Profiles banner and review dialog, doctor line (ADR-0058 PR 2) ([#984](https://github.com/spacingmind/smind/issues/984)) ([9c23946](https://github.com/spacingmind/smind/commit/9c23946ce00f2e221c24f1dbeaf875cd8368bf27))
* **providers:** add Antigravity built-in ACP provider (agy acp) ([#1022](https://github.com/spacingmind/smind/issues/1022)) ([5a0cd1b](https://github.com/spacingmind/smind/commit/5a0cd1bc039331c2ec7cd3e95da822da3a088b8f))
* **relay-web:** the browser relay client: WebCrypto identity, IndexedDB, RelaySocket, controller (web relay client, PR 2 of 4) ([#1006](https://github.com/spacingmind/smind/issues/1006)) ([c0b0d3b](https://github.com/spacingmind/smind/commit/c0b0d3b38afeff3098ea2c13661ce3e79baf262b))
* **relay:** browser Origin allowlist for the grpc-web listener (ADR-0052 H10) ([#1008](https://github.com/spacingmind/smind/issues/1008)) ([57b5cb1](https://github.com/spacingmind/smind/commit/57b5cb1a456dea13dc1bcaa28f3da8a44920a2aa))
* **runs:** a coded folder_busy error replaces the web text match (ADR-0063 follow-up) ([#1026](https://github.com/spacingmind/smind/issues/1026)) ([7bf0596](https://github.com/spacingmind/smind/commit/7bf05968d37b9bb9cda680aa5fcc74a11aa4c6b5))
* **runs:** do not continue an interrupted run that had side effects behind the human's back ([#1023](https://github.com/spacingmind/smind/issues/1023)) ([a38bd14](https://github.com/spacingmind/smind/commit/a38bd14b7df6b173cfa718e2a92da7ac298db0c0))
* **taskrunner:** adopt claude-agent-sdk-go v0.4.4 (client app, effective mode, sandbox fail-closed) ([#1036](https://github.com/spacingmind/smind/issues/1036)) ([71770ca](https://github.com/spacingmind/smind/commit/71770ca28a73cad4120f4ce086b12ae17a249c84))
* **taskrunner:** show the Claude CLI's warnings and plugin errors as session notes; note a silent hook ([#1024](https://github.com/spacingmind/smind/issues/1024)) ([fd05b6b](https://github.com/spacingmind/smind/commit/fd05b6b2a4c67ba52b2d22d972056c24f955b0dc))
* **taskrunner:** spawned agents get a safe proxy environment: http:// for a bare proxy, loopback in NO_PROXY (P0 A3) ([#997](https://github.com/spacingmind/smind/issues/997)) ([36a0848](https://github.com/spacingmind/smind/commit/36a08481ef94aea32577bc9cc6809c26a7590412))
* **transport:** provider calls honour HTTPS_PROXY / HTTP_PROXY / NO_PROXY (E4 R4) ([#983](https://github.com/spacingmind/smind/issues/983)) ([5fc442f](https://github.com/spacingmind/smind/commit/5fc442fa62080170ae60ee5c76c39d073d0a51c0))
* **ui:** replace remaining native &lt;select&gt; elements with Astryx Select ([#1038](https://github.com/spacingmind/smind/issues/1038)) ([ef45c52](https://github.com/spacingmind/smind/commit/ef45c5213fa9988c4e681528c603d18ae7c4d291))
* **verify:** PASS / FAIL / INCONCLUSIVE result (E9 tri-state verify) ([#981](https://github.com/spacingmind/smind/issues/981)) ([3a666da](https://github.com/spacingmind/smind/commit/3a666da0b8782280c57608f52d858bfb86710756))
* **web,forge:** clone projects from your GitHub repositories ([#1039](https://github.com/spacingmind/smind/issues/1039)) ([7521598](https://github.com/spacingmind/smind/commit/7521598b5c579f032214bfcae2ccbaf8d9cb809b))
* **web:** ambient quota notice at 90% used above the composer (ADR-0059 F) ([#985](https://github.com/spacingmind/smind/issues/985)) ([d128c1c](https://github.com/spacingmind/smind/commit/d128c1c32eb912d36c67276df2b08328d3fc5190))
* **web:** Astryx Wave 0 spike (theme, build, 4 primitives behind the wrappers) + ADR-0064 ([#999](https://github.com/spacingmind/smind/issues/999)) ([6c0acb6](https://github.com/spacingmind/smind/commit/6c0acb693fca2d0caee5996314983e537a8be8ba))
* **web:** Astryx Wave 1.1: the Add project primary button is solid again (autofocus handoff in Input) ([#1007](https://github.com/spacingmind/smind/issues/1007)) ([8b4f732](https://github.com/spacingmind/smind/commit/8b4f732b9e26b57de40b75209af582e7c00cc18d))
* **web:** Astryx Wave 1.2: Checkbox renders on Astryx, same props ([#1010](https://github.com/spacingmind/smind/issues/1010)) ([2f17b20](https://github.com/spacingmind/smind/commit/2f17b208d63ef25cdfd8d241e9da1f10fe829c50))
* **web:** Astryx Wave 2.1: Tooltip renders on Astryx, same compound API ([#1016](https://github.com/spacingmind/smind/issues/1016)) ([07670f5](https://github.com/spacingmind/smind/commit/07670f561e6bd98de6b38aa14598ad621ddb90c2))
* **web:** Astryx Wave 2.2: Popover and HoverCard render on Astryx, same exports ([#1021](https://github.com/spacingmind/smind/issues/1021)) ([b3361ff](https://github.com/spacingmind/smind/commit/b3361ffe23b46ef8f553faae7186bad9533db8b1))
* **web:** Astryx Wave 2.3 — DropdownMenu and ContextMenu on Astryx ([#1029](https://github.com/spacingmind/smind/issues/1029)) ([f837c4d](https://github.com/spacingmind/smind/commit/f837c4d86711a3c159485efbf13490d36df7b145))
* **web:** Astryx Wave 3A — migrate Sheet, Tabs, Separator, ScrollArea, SegmentedControl, and Sidebar off radix-ui ([#1028](https://github.com/spacingmind/smind/issues/1028)) ([d1e5790](https://github.com/spacingmind/smind/commit/d1e57905aa252e6045a01a2ed568f8d68840132a))
* **web:** Astryx Wave 3B — Select on Astryx; radix-ui and CVA leave the tree ([#1032](https://github.com/spacingmind/smind/issues/1032)) ([142842d](https://github.com/spacingmind/smind/commit/142842d07b11880294a6539952db4feb42326dbd))
* **web:** migrate the web and desktop UI to Astryx (ADR-0064) ([5d8c1cc](https://github.com/spacingmind/smind/commit/5d8c1cc9c046df650a0e43bec53027c745e9da01))
* **web:** native QR scan + reconnect status as a top-layer dialog (hosted relay client) ([#1081](https://github.com/spacingmind/smind/issues/1081)) ([9907c5a](https://github.com/spacingmind/smind/commit/9907c5adcc2e7b718180e73ee6b9fe45d376465d))
* **web:** one usage fetch at app start and the provider named in the quota notice (ADR-0028 amended) ([#990](https://github.com/spacingmind/smind/issues/990)) ([f22fc14](https://github.com/spacingmind/smind/commit/f22fc149b9a26e99c0723a329cbdab094b54e12c))
* **web:** pair a browser from daemon Settings ([#1043](https://github.com/spacingmind/smind/issues/1043)) ([6a6f124](https://github.com/spacingmind/smind/commit/6a6f124c3b58b7f7245b75a6ee95824572c51435))
* **web:** pairing and connection UI, hosted build gates and browser e2e (web relay client, PR 3 of 4) ([#1017](https://github.com/spacingmind/smind/issues/1017)) ([e41aa42](https://github.com/spacingmind/smind/commit/e41aa4299f6017fde3b8f838a723c3345bfaa603))
* **web:** remove the demo; deploy the real app bundle immutably with its hash published (web relay client, PR 4 of 4) ([#1020](https://github.com/spacingmind/smind/issues/1020)) ([1e6f03a](https://github.com/spacingmind/smind/commit/1e6f03a48a3249249cd2864a6bb28350718b302e))
* **web:** Settings as a modal dialog over the workspace (UI cleanup B3) ([#989](https://github.com/spacingmind/smind/issues/989)) ([7709f8e](https://github.com/spacingmind/smind/commit/7709f8e61164b033312a75c8b1369c572c862799))
* **web:** switches for the global config keys, in Settings and on the Automations page (ADR-0062, B5) ([#992](https://github.com/spacingmind/smind/issues/992)) ([d5ae2c5](https://github.com/spacingmind/smind/commit/d5ae2c52289444149766f6fc0bb2985d3887afb3))
* **web:** the Add project dialog restructure: host chip, method cards, recents, git hint, find-or-switch (create-project C1) ([#993](https://github.com/spacingmind/smind/issues/993)) ([9ecd9aa](https://github.com/spacingmind/smind/commit/9ecd9aac62ba2c0c57113c6094dc03f9480c93ee))
* **web:** UI for the relay device, doctor and push RPCs that already exist (B6) ([#994](https://github.com/spacingmind/smind/issues/994)) ([33d5996](https://github.com/spacingmind/smind/commit/33d599676dcf467ca864cde1fd325f4b930884db))
* **workspace,web:** create-project C2 New project (workspace.create newFolder) ([#1033](https://github.com/spacingmind/smind/issues/1033)) ([d96eae5](https://github.com/spacingmind/smind/commit/d96eae5ece091a91bac55d62cdabe246d08e73b1))
* **workspace,wsapi,web:** create-project C3 Clone from Git by URL ([#1034](https://github.com/spacingmind/smind/issues/1034)) ([093bcc5](https://github.com/spacingmind/smind/commit/093bcc56a78da5d8d55820f12ad38ac00c2f795d))
* **workspace:** configurable worktree root (worktrees.root) ([#1078](https://github.com/spacingmind/smind/issues/1078)) ([1c2e940](https://github.com/spacingmind/smind/commit/1c2e940e815a160dd020aeb72b04d30c36e535c7))


### Bug Fixes

* **accounts,proxy,quota:** a dead refresh token is terminal; usage fetches spread after a sleep (C5b) ([#1002](https://github.com/spacingmind/smind/issues/1002)) ([0707ee0](https://github.com/spacingmind/smind/commit/0707ee0bf14f14e5ed405caed51f269fe3a65a00))
* **daemon:** git runs no textconv, external diff or fsmonitor from repo config: one shared hardening, every call site audited (P0 A2) ([#996](https://github.com/spacingmind/smind/issues/996)) ([e870917](https://github.com/spacingmind/smind/commit/e87091783abfa0df8d72747c340826980a634ca5))
* **docs:** ADR-0064 names the build guard that replaced check-demo-build.mjs ([5ad2a97](https://github.com/spacingmind/smind/commit/5ad2a97a984b9c282b2e38ed9488ff2b1ca5314b))
* **runs,quota:** Retry-After/RetryInfo hints, account_blocked kind, no fallback after streamed output (C5a) ([#1001](https://github.com/spacingmind/smind/issues/1001)) ([9b65a07](https://github.com/spacingmind/smind/commit/9b65a0737559da31b36be25a9b88bada5177a4e2))
* **taskrunner:** Codex spend-limit errors are a plan limit (fail over like usageLimitExceeded); Add project path placeholder says folder ([#995](https://github.com/spacingmind/smind/issues/995)) ([339654c](https://github.com/spacingmind/smind/commit/339654c0ed6121adccf8329db2a71034efd83b40))
* **web:** every dialog keeps the surface it had: page background, 1px border and shadow (Astryx painted a whiter fill with no border) ([#1013](https://github.com/spacingmind/smind/issues/1013)) ([489729b](https://github.com/spacingmind/smind/commit/489729b0d02418baa58f8f0578528fd3207e7b5f))
* **web:** lowercase built-in host labels within project notices ([#1041](https://github.com/spacingmind/smind/issues/1041)) ([c9632e3](https://github.com/spacingmind/smind/commit/c9632e3de514bc2c3dff0490cd98e20dbb293ab0))
* **web:** port the ADR-0064 cascade layer-order guard into check-hosted-build ([bf255db](https://github.com/spacingmind/smind/commit/bf255db876773452425042cc495c2e4b8433b8b8))
* **web:** Radix overlays opened inside a dialog portal into it ([#1027](https://github.com/spacingmind/smind/issues/1027)) ([a0c742a](https://github.com/spacingmind/smind/commit/a0c742a4e8dd1a3f3f3c435897c6ce143970084d))
* **web:** the full cascade layer order is really first: drop the Astryx plugin's own [@layer](https://github.com/layer) statement, enforce it in the build check (Wave 1) ([#1009](https://github.com/spacingmind/smind/issues/1009)) ([596b137](https://github.com/spacingmind/smind/commit/596b137cac1c65b264735b7bb4bed0d537e97982))

## [0.22.0](https://github.com/spacingmind/smind/compare/v0.21.0...v0.22.0) (2026-11-25)


### Features

* **browser:** a per-run socket with a peer-credential check replaces the token (PR 3b-2) ([#960](https://github.com/spacingmind/smind/issues/960)) ([718e3d9](https://github.com/spacingmind/smind/commit/718e3d92d78215deba46356101aacb09bf8e67fd))
* **browser:** an enforcing proxy for every browser connection, WebSocket included (ADR-0061, PR 1b) ([#949](https://github.com/spacingmind/smind/issues/949)) ([35a1768](https://github.com/spacingmind/smind/commit/35a176897cea368e1aa476ed69e7216f63067282))
* **browser:** human-only enable flag and per-workspace allowlist (PR 3) ([#957](https://github.com/spacingmind/smind/issues/957)) ([ce9ca74](https://github.com/spacingmind/smind/commit/ce9ca744d6b46575fa43996704a701c46dce60be))
* **browser:** land the browser-for-agents wave (ADR-0061 PRs 1b-4, off by default) ([2a241cd](https://github.com/spacingmind/smind/commit/2a241cd4aafef466d56d56fc8c0bf3ba5234df0f))
* **browser:** per-session proxy authentication through CDP Fetch.authRequired (PR 3b-1) ([#958](https://github.com/spacingmind/smind/issues/958)) ([f8531d7](https://github.com/spacingmind/smind/commit/f8531d744103d58481fc6373c09d232b2f1d0785))
* **browser:** pre-allow the browser tools on the Claude path (one card per call) ([#974](https://github.com/spacingmind/smind/issues/974)) ([e1be669](https://github.com/spacingmind/smind/commit/e1be669c9f64cf532d33759dab0ae12ce85ae610))
* **browser:** the daemon-side permission gate opens the browser (PR 4) ([#962](https://github.com/spacingmind/smind/issues/962)) ([620e7f2](https://github.com/spacingmind/smind/commit/620e7f2c25ebb19b9a350840ce9f708e894994b8))
* **browser:** the provider reach table decides who gets the browser (PR 5) ([#969](https://github.com/spacingmind/smind/issues/969)) ([8b34f4c](https://github.com/spacingmind/smind/commit/8b34f4ca4d73714a933f009b75ccd566e912eb72))
* **browser:** the read-only browser tools, shipped dark (ADR-0061, PR 2) ([#955](https://github.com/spacingmind/smind/issues/955)) ([760f04e](https://github.com/spacingmind/smind/commit/760f04eca5c2d8d262d91a278316d253bf77820a))
* **taskrunner:** note when Claude starts in a different permission mode than requested (E1.2) ([#950](https://github.com/spacingmind/smind/issues/950)) ([cf6f3d3](https://github.com/spacingmind/smind/commit/cf6f3d3df2ed8ac6da148194dcd19110de26b7b8))
* **web:** Settings -&gt; Browser, the per-workspace switch, allowlist and limits (PR B3) ([#971](https://github.com/spacingmind/smind/issues/971)) ([60e7b22](https://github.com/spacingmind/smind/commit/60e7b224fcb217b6efb6b71f116d60af1bb8e8eb))


### Bug Fixes

* **browser:** a refusal that closes before the child's write reads as a refusal ([#964](https://github.com/spacingmind/smind/issues/964)) ([2138b83](https://github.com/spacingmind/smind/commit/2138b8340ece5fcd3ef60abbe68275036c3cc170))
* **browser:** grants end with the run's socket; fleet peers named by DNS are denied by address (PR 6) ([#970](https://github.com/spacingmind/smind/issues/970)) ([8e39da2](https://github.com/spacingmind/smind/commit/8e39da2e55b9f50f95ca1917d57e2289b6f1d198))
* **browser:** live-run findings: wrapping card options, neutral browser cards, quiet browser noise, a lean snapshot, plain refusals ([#973](https://github.com/spacingmind/smind/issues/973)) ([d9a4175](https://github.com/spacingmind/smind/commit/d9a41750a9db3ed131dc87acf017e7c7d6811a78))

## [0.21.0](https://github.com/spacingmind/smind/compare/v0.20.0...v0.21.0) (2026-11-15)


### ⚠ BREAKING CHANGES

* **permissions:** an agent run can no longer answer, approve or deny requests, or edit profiles, from its own shell. When `SMIND_AGENT_RUN` or `SMIND_RUN_ID` is set, the CLI refuses `smind task approve|deny|answer`, `smind permission ...`, `smind host approve|reject`, `smind relay devices approve|revoke`, `smind profile add|edit` and `smind profile seed ... --apply`. The compiled-in floor rule `no-self-approve` denies the same commands however they are wrapped, and no `policy.yaml` rule can allow them. Scripts that did this from an agent shell must hand the step to a human ([#863](https://github.com/spacingmind/smind/issues/863), [#878](https://github.com/spacingmind/smind/issues/878)).
* **permpolicy:** a new compiled-in floor rule `no-catastrophic` denies recursive deletes of the root, the home or top-level system directories, formatting or zeroing a device, fork bombs, and power-off, including inside command runners. A `policy.yaml` allow rule cannot override it ([#884](https://github.com/spacingmind/smind/issues/884)).
* **desktop:** desktop notifications stay off until you turn them on in Settings > Notifications. Permission notifications now use fixed text and no longer show the command ([#909](https://github.com/spacingmind/smind/issues/909)).
* **desktop:** the native IPC bridge answers only to the app's own origin. A page loaded from any other origin in a desktop window gets no native commands ([#922](https://github.com/spacingmind/smind/issues/922)).
* **desktop:** apps from this release on refuse an update whose signature does not carry its version (`requireSignedVersion`). Every release since v0.11.0 carries it, so installed apps are unaffected ([#913](https://github.com/spacingmind/smind/issues/913)).

### Features

* **browser:** CDP client, headless session and URL policy for the agent browser (ADR-0061, PR 1) ([#936](https://github.com/spacingmind/smind/issues/936)) ([3fc1c06](https://github.com/spacingmind/smind/commit/3fc1c063761a88e3e8d8ea26f7194c96864822a1))
* **chat:** edit and retry a prompt, and show what a fork came from (ADR-0057 PR2) ([#875](https://github.com/spacingmind/smind/issues/875)) ([342230f](https://github.com/spacingmind/smind/commit/342230f9d4ae243be5c0e21a14cb4b4df9f33a97))
* **chat:** fork a chat at a finished turn (ADR-0057 PR1: data model, Claude fork, labelled fallback, CLI, web) ([#869](https://github.com/spacingmind/smind/issues/869)) ([b94c615](https://github.com/spacingmind/smind/commit/b94c6156bb9549269e16bcc30a2b506bf8c9ea08))
* **crash:** record daemon panics locally and show them in smind doctor ([#895](https://github.com/spacingmind/smind/issues/895)) ([742fcb7](https://github.com/spacingmind/smind/commit/742fcb71ad775ed5bab109d5b217ec98832d45ff))
* **desktop:** context menu items that cannot run are disabled, same flags for web and native ([#902](https://github.com/spacingmind/smind/issues/902)) ([bec3e56](https://github.com/spacingmind/smind/commit/bec3e56bc8c103763e3176b6f92c11dd9e534b9f))
* **desktop:** drag a tab along its strip to reorder it, with a drop indicator ([#925](https://github.com/spacingmind/smind/issues/925)) ([30a5e0e](https://github.com/spacingmind/smind/commit/30a5e0eb62e1dd42f15126849b95798735e440ad))
* **desktop:** inactive-window styling, reduced motion, contrast and transparency fallbacks, shortcut tooltips ([#911](https://github.com/spacingmind/smind/issues/911)) ([c30f407](https://github.com/spacingmind/smind/commit/c30f4074a05d60222278c2b1aa7901c3eadec631))
* **desktop:** land the desktop wave (release hygiene, native feel, terminal, notifications, UI review, IPC guard) ([77ec4a9](https://github.com/spacingmind/smind/commit/77ec4a95da01553b8186fdd80a4edda06c41ef01))
* **desktop:** native context menus for task rows, tabs, files and the sidebar ([#899](https://github.com/spacingmind/smind/issues/899)) ([d93b445](https://github.com/spacingmind/smind/commit/d93b445bbf342f9e049a5f7a57a0cb21ff6a85bc))
* **desktop:** no banner over the task in front, held while typing, coalesced bursts ([#920](https://github.com/spacingmind/smind/issues/920)) ([9afa043](https://github.com/spacingmind/smind/commit/9afa043da0325b804e30b88abaff55541b47b6a5))
* **desktop:** open a task in its own window, one window per task (Rust half) ([#917](https://github.com/spacingmind/smind/issues/917)) ([b5ccdf8](https://github.com/spacingmind/smind/commit/b5ccdf873452919064597a9fffc6b5c77c2c994f))
* **desktop:** Open in new window on the task menu, the short task route and the task-window layout (web half) ([#918](https://github.com/spacingmind/smind/issues/918)) ([5cbc773](https://github.com/spacingmind/smind/commit/5cbc77389da69fe318b8c0f09ddd74ade81196a4))
* **desktop:** question and failure notifications with fixed text, consent, and per-kind switches ([#909](https://github.com/spacingmind/smind/issues/909)) ([27d31fe](https://github.com/spacingmind/smind/commit/27d31fe92f25cb610e52372fe6d2dc78f7c847b8))
* **desktop:** Settings, Inbox and Automations keep the sidebar so the traffic lights never overlap content ([#910](https://github.com/spacingmind/smind/issues/910)) ([6d87a89](https://github.com/spacingmind/smind/commit/6d87a89615b3d77a516c2c2596966489f35cfb46))
* **desktop:** tab chips that shrink then scroll, edge fades and an overflow menu ([#921](https://github.com/spacingmind/smind/issues/921)) ([8508c1a](https://github.com/spacingmind/smind/commit/8508c1a33e5b69af16dcf7c3dd75628f7cd8afa0))
* **desktop:** the audit build refuses to start against the real daemon ([#892](https://github.com/spacingmind/smind/issues/892)) ([b64e6e4](https://github.com/spacingmind/smind/commit/b64e6e4a63e46f483f6c88ba7162b0d4b117828a))
* **desktop:** the IPC bridge answers to the proxy origin only ([#922](https://github.com/spacingmind/smind/issues/922)) ([1a48e13](https://github.com/spacingmind/smind/commit/1a48e135c22195d218f9e4d193a92aca632d75c6))
* **desktop:** the main window has a minimum size, and a smaller saved size is corrected ([#906](https://github.com/spacingmind/smind/issues/906)) ([0f581ad](https://github.com/spacingmind/smind/commit/0f581ad3659df9177657f5b8a6e3b8731a789ada))
* **desktop:** the open task and tab come back after quitting with Cmd+Q ([#914](https://github.com/spacingmind/smind/issues/914)) ([a0259c0](https://github.com/spacingmind/smind/commit/a0259c0b63cd3b66e08421894d095eb9974669a1))
* **desktop:** the Settings nav shrinks to an icon rail at narrow widths ([#912](https://github.com/spacingmind/smind/issues/912)) ([3b4e2a0](https://github.com/spacingmind/smind/commit/3b4e2a024085d1e8d9baa2e8ac475f6bdf554387))
* **failure:** context-window, session-budget and too-many-denials classes, readable text for every class (R3a-1) ([#870](https://github.com/spacingmind/smind/issues/870)) ([d3228a7](https://github.com/spacingmind/smind/commit/d3228a7881c9fe145e57288ff65df895aab1d025))
* **fleet:** say which host holds the full history of a remote run (ADR-0053 AC9) ([#853](https://github.com/spacingmind/smind/issues/853)) ([6adb3be](https://github.com/spacingmind/smind/commit/6adb3bee35affbf3743a11baf41b6b377c71f13b))
* **mobile:** chat fork on the task screen: fork action, banner, inherited turns (ADR-0057 PR 1b) ([#880](https://github.com/spacingmind/smind/issues/880)) ([004429f](https://github.com/spacingmind/smind/commit/004429f89d9beacb51a808674fdf9a221eea2c12))
* **permissions:** saved grants UI, the scoped always-allow control and the Saved grants lists (ADR-0055 PR4b) ([#890](https://github.com/spacingmind/smind/issues/890)) ([a729d47](https://github.com/spacingmind/smind/commit/a729d47d263f4f76dee5d0e62e7027e673902111))
* **permissions:** saved grants, the daemon half of allow always in this project (ADR-0055 PR4a) ([#886](https://github.com/spacingmind/smind/issues/886)) ([c7ca5ad](https://github.com/spacingmind/smind/commit/c7ca5adeecac52a97497db51796c117a6b544b47))
* **permpolicy:** never-list floor preset, no-catastrophic (E1.1) ([#884](https://github.com/spacingmind/smind/issues/884)) ([e2fb8b7](https://github.com/spacingmind/smind/commit/e2fb8b75e2a07fe034d6a4e8cd5daf55a6bfb9cd))
* **profiles:** role pack sync — profile seed roles --check/--diff/--apply, human-only profile gates (ADR-0058 PR1) ([#878](https://github.com/spacingmind/smind/issues/878)) ([7d4efef](https://github.com/spacingmind/smind/commit/7d4efef39fc498174d3c7ed8b2105887d7bc67a8))
* **questions:** ACP elicitation questions reach the human (ADR-0055 PR2, ACP half) ([#881](https://github.com/spacingmind/smind/issues/881)) ([28cbe9b](https://github.com/spacingmind/smind/commit/28cbe9bcd103d47df610550986d8e30185d98102))
* **questions:** agent questions reach the human, Claude path, inbox, CLI and web card (ADR-0055 PR1) ([#862](https://github.com/spacingmind/smind/issues/862)) ([a3727c7](https://github.com/spacingmind/smind/commit/a3727c73343a0abacddfba3cd4129190a14792d4))
* **questions:** the mobile agent-question card and the question push (ADR-0055 PR3) ([#883](https://github.com/spacingmind/smind/issues/883)) ([aa48771](https://github.com/spacingmind/smind/commit/aa48771ea8d2c3cd3c15b104ff1d0ffbf2860d21))
* **release:** macOS Developer ID signing and notarization, prepared and gated on the Apple account ([#919](https://github.com/spacingmind/smind/issues/919)) ([d757844](https://github.com/spacingmind/smind/commit/d7578446a3fdfe3dffbc04eadfd714b8c90cff31))
* **release:** require CI green on the release commit before publishing ([#888](https://github.com/spacingmind/smind/issues/888)) ([7fff46a](https://github.com/spacingmind/smind/commit/7fff46ad2498353e49e635ca68ca43e2b87daec2))
* **release:** require the signed version in the updater and refuse unsigned-version releases ([#913](https://github.com/spacingmind/smind/issues/913)) ([9c9fb60](https://github.com/spacingmind/smind/commit/9c9fb6055f4ff491f03c407bad95471555dcbdc4))
* **release:** verify the release artifact set before anything is uploaded ([#887](https://github.com/spacingmind/smind/issues/887)) ([e67d5e8](https://github.com/spacingmind/smind/commit/e67d5e80dd11ed32750aaf61c4cf6a90ac7773fb))
* **runs:** cache rebuilt histories and rebuild a cheap one on open (ADR-0053 AC13) ([#848](https://github.com/spacingmind/smind/issues/848)) ([bba5188](https://github.com/spacingmind/smind/commit/bba5188cb623fd321a1fb40471284e452adb431d))
* **runs:** load an ACP run's full history via session/load on a confirmed human request (ADR-0053) ([#850](https://github.com/spacingmind/smind/issues/850)) ([9d96985](https://github.com/spacingmind/smind/commit/9d96985c79ee544780b712bf41c30527e831ebb8))
* **steward:** per-axis digest, pass clock from creation, base_unresolved (ADR-0054 pre-pilot) ([#861](https://github.com/spacingmind/smind/issues/861)) ([a4bff50](https://github.com/spacingmind/smind/commit/a4bff508a98b64ff403b9d91b4df102b781a65ac))
* **steward:** two-axis review digest, prompts and two seats, flag off (ADR-0054 P2) ([#847](https://github.com/spacingmind/smind/issues/847)) ([a032bdb](https://github.com/spacingmind/smind/commit/a032bdbff6ba418a916fdc2dcc82c048e05072c5))
* **steward:** two-axis review inbox item, review card and CLI (ADR-0054 P3) ([#851](https://github.com/spacingmind/smind/issues/851)) ([4b8bbc4](https://github.com/spacingmind/smind/commit/4b8bbc4c25233a74f596b28df6dc88806305f498))
* **steward:** two-axis review on mobile, combined sentence and Partial chip (ADR-0054 P4) ([#852](https://github.com/spacingmind/smind/issues/852)) ([5d1bd91](https://github.com/spacingmind/smind/commit/5d1bd919241e836f476001b0343d1ed82829f175))
* **steward:** two-axis review schema, verdict checks and combine, flag off (ADR-0054 P1) ([#845](https://github.com/spacingmind/smind/issues/845)) ([c411c11](https://github.com/spacingmind/smind/commit/c411c1113cac3c822a5a8f1c84071d33f65e115e))
* **terminal:** Ctrl+click path:line and URL links open the file at the line or the system browser ([#889](https://github.com/spacingmind/smind/issues/889)) ([b1e385a](https://github.com/spacingmind/smind/commit/b1e385ab86fe0c1e918a88974d6b994cb85233ec))
* **terminal:** restart an exited terminal and keep its output ([#893](https://github.com/spacingmind/smind/issues/893)) ([03f8f1c](https://github.com/spacingmind/smind/commit/03f8f1c6f1fa9923321e532aeedcc10c12ef1175))
* **terminal:** Send to agent adds removable context chips instead of raw text ([#900](https://github.com/spacingmind/smind/issues/900)) ([0820a44](https://github.com/spacingmind/smind/commit/0820a44cbb1366f84b2be56a4fd81ef47681f8e7))
* **terminal:** Send to agent menus on the terminal and the file editor ([#898](https://github.com/spacingmind/smind/issues/898)) ([7cd19c4](https://github.com/spacingmind/smind/commit/7cd19c4d7cffd1b19c3de55f41e622649ad9f4bb))
* **ui:** calmer permission and question cards: one surface, a quieter Deny, reason on request ([#907](https://github.com/spacingmind/smind/issues/907)) ([bd3eec9](https://github.com/spacingmind/smind/commit/bd3eec9fa9ff602911a5d29be6fbf7fb78d86475))
* **ux:** Deny with a reason, new-file content, demo card parity; daemon-down cause once ([#872](https://github.com/spacingmind/smind/issues/872)) ([cec8c58](https://github.com/spacingmind/smind/commit/cec8c58f9378b661e8f2b455b47365b79c5b9b78))
* **web,mobile:** deny reason textarea with a counter and rune counting; labelled chips on the task composer at 390 ([#876](https://github.com/spacingmind/smind/issues/876)) ([b97e7a5](https://github.com/spacingmind/smind/commit/b97e7a53e92f5dca8b4a718c2630e8ef26c7785a))
* **web,mobile:** surfaces for the human-action failure classes and the daemon's failure sentence (R3a-2) ([#874](https://github.com/spacingmind/smind/issues/874)) ([7f01901](https://github.com/spacingmind/smind/commit/7f0190196c006e2cefaf93ba30930a22f0c5024c))
* **web:** a split starts at the ratio last set in its workspace ([#938](https://github.com/spacingmind/smind/issues/938)) ([1b1e304](https://github.com/spacingmind/smind/commit/1b1e30430fb1c43946559a7d4a2321ee4675bc35))
* **web:** chat surface E-a, one run-state line under the composer, stateful chips, folded tool rows, wider column ([#928](https://github.com/spacingmind/smind/issues/928)) ([4a8eae6](https://github.com/spacingmind/smind/commit/4a8eae69ec56baca808853b64dd99ffae19f2694))
* **web:** chat surface E-b, a provider rail in the model picker, and a readable Detail control ([#930](https://github.com/spacingmind/smind/issues/930)) ([784aa4c](https://github.com/spacingmind/smind/commit/784aa4cb02358cfbd754955ee62a5335e8298ed9))
* **web:** chat surface E-c, one primary git action with a menu in the Diff header ([#935](https://github.com/spacingmind/smind/issues/935)) ([cd04a52](https://github.com/spacingmind/smind/commit/cd04a5291eb30aa2141a86780871d22e9acac367))
* **web:** first-run home, two action cards instead of an unusable composer when no project exists ([#934](https://github.com/spacingmind/smind/issues/934)) ([896fb15](https://github.com/spacingmind/smind/commit/896fb15fc0637e9a58eecebd544408da07e23312))
* **web:** guided first run: a Get started card on the home screen (ADR-0059 item A) ([#885](https://github.com/spacingmind/smind/issues/885)) ([0989d1e](https://github.com/spacingmind/smind/commit/0989d1e18713a45af3f4a8d468f910a71fcbf5ec))
* **web:** home composer gets Attach and the effort chip; chips are labelled at 390 ([#873](https://github.com/spacingmind/smind/issues/873)) ([2f96a00](https://github.com/spacingmind/smind/commit/2f96a007c9fbfab088dadd9beb11121cd6b6744a))
* **web:** picker rail initials for unmarked providers, and a sign-in empty state for unavailable ones ([#932](https://github.com/spacingmind/smind/issues/932)) ([b65e7d1](https://github.com/spacingmind/smind/commit/b65e7d10d0c59275cf057e6faa5da825863d751e))
* **web:** sidebar rows keep the title, pinned Needs you section, Ready to review bucket ([#923](https://github.com/spacingmind/smind/issues/923)) ([b1f5750](https://github.com/spacingmind/smind/commit/b1f575056566a97f07576807a4949f1c2dd2cdce))
* **web:** strip chips and the overflow menu number repeated titles with one function ([#927](https://github.com/spacingmind/smind/issues/927)) ([951e7f2](https://github.com/spacingmind/smind/commit/951e7f263c570f2b42a393ed38ea2db342472154))
* **web:** the first-run providers step reads as done when an agent is ready ([#940](https://github.com/spacingmind/smind/issues/940)) ([30f50ea](https://github.com/spacingmind/smind/commit/30f50eae70ec93940965c65a4759643f86a4e680))
* **web:** the rail's Profiles tab gets its own icon and an all-providers name ([#933](https://github.com/spacingmind/smind/issues/933)) ([6383cf6](https://github.com/spacingmind/smind/commit/6383cf6560fc5d3121f500ccb144eb42cdededa3))


### Bug Fixes

* **desktop:** notification clicks open the task and focus the exact card ([#901](https://github.com/spacingmind/smind/issues/901)) ([043b871](https://github.com/spacingmind/smind/commit/043b871dc1905e57de1ab6fed9d5d3a792c5b7f9))
* **grants-ui:** a void, expired or revoked grant row shows only its reason, no expiry countdown ([#896](https://github.com/spacingmind/smind/issues/896)) ([91c0246](https://github.com/spacingmind/smind/commit/91c0246aa173f1ebb2155323086f04e0f9188e61))
* **history,failure:** rebuilder compaction/legacy/long-cwd fixes and new Codex error classes ([#854](https://github.com/spacingmind/smind/issues/854)) ([106b2ad](https://github.com/spacingmind/smind/commit/106b2ad6c5c3f42a5d32eb8250414eafbbb0903a))
* **permissions:** an agent cannot answer its own requests from its shell (CLI refusal + no-self-approve floor rule) ([#863](https://github.com/spacingmind/smind/issues/863)) ([22eb507](https://github.com/spacingmind/smind/commit/22eb507a08c1c8ce64f67523cf40efcd6f7349cf))
* **proxy:** bound upstream calls per request so a long SSE stream is not cut at 60 s ([#856](https://github.com/spacingmind/smind/issues/856)) ([8e8ebb4](https://github.com/spacingmind/smind/commit/8e8ebb4040515634baa53a031d3dfeae68ade6a8))
* **quota:** scope overage-only and Fable-only 429s to the model, never the whole account ([#859](https://github.com/spacingmind/smind/issues/859)) ([b7412e9](https://github.com/spacingmind/smind/commit/b7412e9caaa4e4ab0401fb04bc4d257354be9ff7))
* **steward:** prune planted autoloads from the single review seat's scratch tree ([#849](https://github.com/spacingmind/smind/issues/849)) ([6621f5d](https://github.com/spacingmind/smind/commit/6621f5d037d62a1e4ffff393dbccf6310d3b0183))
* **terminal:** hide the cursor while a session has ended and restore it on restart ([#894](https://github.com/spacingmind/smind/issues/894)) ([a2977dd](https://github.com/spacingmind/smind/commit/a2977dd0e456d75f4d2599d49a20c69525598476))
* **ui:** home providers card polish (natural-height done card, short signed-out summary) ([#945](https://github.com/spacingmind/smind/issues/945)) ([1fd9718](https://github.com/spacingmind/smind/commit/1fd9718d1cd42747271559eb9da7376ac30a16fd))
* **ux:** daemon-down cause and Retry, ? shortcuts overlay, Profiles naming, no per-task cost chip ([#860](https://github.com/spacingmind/smind/issues/860)) ([cf7bae2](https://github.com/spacingmind/smind/commit/cf7bae28b81c024a224c5c26d9974acd5e88f766))
* **web:** failure cards polish: short footer label, no repeated hints, no re-run icon on human-action failures ([#877](https://github.com/spacingmind/smind/issues/877)) ([d6b3601](https://github.com/spacingmind/smind/commit/d6b3601c9555c709670272a2f7fb57c20473a18b))
* **web:** question card polish: Other label, dock separator, long-question collapse ([#871](https://github.com/spacingmind/smind/issues/871)) ([05179da](https://github.com/spacingmind/smind/commit/05179da1f15be44146644d8bb6c661c85c8b7f49))
* **web:** show the trimmed-history notice only when something was trimmed ([#915](https://github.com/spacingmind/smind/issues/915)) ([37a698b](https://github.com/spacingmind/smind/commit/37a698b2a7739285681a6ca0894ea35acbdcd5cc))
* **web:** strip chips take their natural width while the strip has room ([#929](https://github.com/spacingmind/smind/issues/929)) ([cceb232](https://github.com/spacingmind/smind/commit/cceb23235069a02141f3c6deb427c6d360288d5d))
* **web:** the command palette's task subtitle is the project name, not the branch slug ([#939](https://github.com/spacingmind/smind/issues/939)) ([b7901fd](https://github.com/spacingmind/smind/commit/b7901fd5e9804e45052e6c8b9517a0fec9e33b92))
* **web:** the context chip's remove control is always visible, 24px, and named per kind ([#904](https://github.com/spacingmind/smind/issues/904)) ([b3f8e71](https://github.com/spacingmind/smind/commit/b3f8e7198d6b0812ce274487db3fe5c31c390572))
* **web:** the Diff header stacks by its pane's width, so a narrow split pane no longer collides ([#941](https://github.com/spacingmind/smind/issues/941)) ([8113743](https://github.com/spacingmind/smind/commit/81137431e860650d791c40ba7d137b60288be87e))
* **web:** the terminal draws on the pane surface, not a darker background ([#937](https://github.com/spacingmind/smind/issues/937)) ([e4750c6](https://github.com/spacingmind/smind/commit/e4750c66499500f0837ab9a936b94b5d510e6e63))

## [0.20.0](https://github.com/spacingmind/smind/compare/v0.19.0...v0.20.0) (2026-11-05)


### ⚠ BREAKING CHANGES

* **runs:** detailed run history older than 30 days is deleted on upgrade, about 2 minutes after the daemon starts. A finished run of an archived (or system) task keeps its run row, final answer, usage and failure class; its tool calls and outputs are removed. Set `runs.historyRetentionDays: 0` (or `SMIND_RUN_HISTORY_RETENTION_DAYS=0`) before upgrading to keep everything. `smind runs prune --dry-run` shows what would go, and `smind db compact` reclaims the space of an existing database ([#829](https://github.com/spacingmind/smind/issues/829), [#840](https://github.com/spacingmind/smind/issues/840)).
* **runs:** finished runs are now stored as a skeleton (ADR-0053). Thinking text is not kept. Answer text over 32 KiB and tool inputs/results over 8 KiB keep a 4 KiB head and a 4 KiB tail plus their size and hash. A human can load the full history from the provider's own session where it still exists ("Load full history", `run.logs` `detail: full`); agents always read the skeleton. Runs finished before the upgrade are not converted ([#836](https://github.com/spacingmind/smind/issues/836), [#837](https://github.com/spacingmind/smind/issues/837), [#838](https://github.com/spacingmind/smind/issues/838)).
* **runs:** streamed text and thinking chunks are persisted coalesced (up to 4 KiB per row). A process killed mid-stream (kill -9, power loss) can lose up to 250 ms or 4 KiB of the last output of each running run ([#835](https://github.com/spacingmind/smind/issues/835)).

### Features

* **cli:** smind doctor warns about provider-side session retention (ADR-0053 H8) ([#841](https://github.com/spacingmind/smind/issues/841)) ([bff7f64](https://github.com/spacingmind/smind/commit/bff7f64225a6fcbc20e8f379fae4d2c0d5f5cbc1))
* **debug:** run-stats, a read-only measurement of run_events (ADR-0053 PR0) ([#832](https://github.com/spacingmind/smind/issues/832)) ([3f59985](https://github.com/spacingmind/smind/commit/3f599852fcddb123f00d79b332f5fb20670f290b))
* **history:** claude-native and codex-native history rebuilders (ADR-0053) ([#837](https://github.com/spacingmind/smind/issues/837)) ([3890359](https://github.com/spacingmind/smind/commit/3890359b61ee7d312c581e9a2406cea766209f46))
* **history:** read contract for rebuilt history, human-only Load full history (ADR-0053) ([#838](https://github.com/spacingmind/smind/issues/838)) ([546f845](https://github.com/spacingmind/smind/commit/546f845337dea980e5dc602ff8792573407d15fc))
* **runs:** finalizer, skeleton rows and native_ref (ADR-0053) ([#836](https://github.com/spacingmind/smind/issues/836)) ([6d2ce57](https://github.com/spacingmind/smind/commit/6d2ce57734808b25f00c7e0ea5846d17cab46e1c))
* **runs:** prune detailed run history after 30 days ([#829](https://github.com/spacingmind/smind/issues/829)) ([847123c](https://github.com/spacingmind/smind/commit/847123c983d5f47810e2c5d2373b2a76802e42c5))
* **runs:** retention keeps a skeleton run's rows and deletes only its excerpts (ADR-0053) ([#840](https://github.com/spacingmind/smind/issues/840)) ([56b3358](https://github.com/spacingmind/smind/commit/56b33588360aeacd1bad2ebc7139525877a70cef))


### Bug Fixes

* **debug:** run-stats attributes a result event to its call's tool ([#833](https://github.com/spacingmind/smind/issues/833)) ([edfead2](https://github.com/spacingmind/smind/commit/edfead2e8c18b640bf931a5d24b26c82f4725c7a))
* **server:** answer 404 for /debug/pprof/ when pprof is off ([#825](https://github.com/spacingmind/smind/issues/825)) ([2b8a5e2](https://github.com/spacingmind/smind/commit/2b8a5e21da96f9621df29590528a061d25efca99))
* **ui:** keep the landing tour clean of the history note; align the mobile Load full history button ([#839](https://github.com/spacingmind/smind/issues/839)) ([4ac02f1](https://github.com/spacingmind/smind/commit/4ac02f1327c76f81fff9178cb82d9c78f1524279))


### Performance Improvements

* **runs:** coalesce persisted chunk rows at write time (ADR-0053 H3) ([#835](https://github.com/spacingmind/smind/issues/835)) ([a38bb70](https://github.com/spacingmind/smind/commit/a38bb70cf601a46c7ca7905f843063783e0706aa))
* **runs:** lazy run history with a byte budget, pprof and smind debug memory ([#823](https://github.com/spacingmind/smind/issues/823)) ([84b52fb](https://github.com/spacingmind/smind/commit/84b52fb39c3fa7dedc315fcb2ea1d5e7cae0f266))

## [0.19.0](https://github.com/spacingmind/smind/compare/v0.18.0...v0.19.0) (2026-11-04)


### ⚠ BREAKING CHANGES

* **codex:** `thinkingLevel` now takes provider-scoped values. For a Codex run it is one of the efforts the model lists (`provider.list` model `efforts` / `defaultEffort`, e.g. `low`, `medium`, `high`, `xhigh` for gpt-6.1-sol), sent as `turn/start.effort`. An explicit level the model does not list, including `off`, is rejected naming the supported efforts, where it used to be silently ignored. An inherited level (queue delivery, failover, retry, profile pin, older task rows) that the new provider/model does not support is dropped with a visible run note instead of failing the run ([#820](https://github.com/spacingmind/smind/issues/820)).


### Features

* **codex:** per-run reasoning effort discovered per model ([#820](https://github.com/spacingmind/smind/issues/820)) ([2b9d6cb](https://github.com/spacingmind/smind/commit/2b9d6cb7b2e12ee2b5112f1e3c7f6d894a54a028))

## [0.18.0](https://github.com/spacingmind/smind/compare/v0.17.0...v0.18.0) (2026-11-02)


### ⚠ BREAKING CHANGES

* **permissions:** heredoc bodies are elided from every permission detail and tool call a client receives (web, mobile, relay, CLI, MCP `task_logs`): `detail.command` and the tool call's `input.command`/`title` show `<<TAG [heredoc N bytes]`, `detail.heredocs` lists `{index, bytes}`, and an echoed body in a tool `result` is replaced by the same marker. A human reveals a body with `permission.revealHeredoc` / `run.revealToolHeredoc`, `smind permission show --reveal` or the "Show heredoc" toggle. Clients that parsed the raw command from these fields must switch to the reveal. Policy decisions are unchanged: the engine still evaluates the raw command ([#810](https://github.com/spacingmind/smind/issues/810), [#813](https://github.com/spacingmind/smind/issues/813), [#816](https://github.com/spacingmind/smind/issues/816)).
* **steward:** the `steward_verdict_submit` tool / `steward.verdict.submit` RPC takes the verdict document in `submission` (was `verdict`); the old name is refused with an error that names `submission` ([#807](https://github.com/spacingmind/smind/issues/807)).


### Features

* **mobile:** plugin panel renderer for ui:1 views (plugins wave C, PC3) ([#790](https://github.com/spacingmind/smind/issues/790)) ([9f58b44](https://github.com/spacingmind/smind/commit/9f58b446aacede578a1a9a5f135b6a64bdd5833b))
* **mobile:** reveal elided heredoc bodies on the permission card and the tool row (reveal step 5) ([#818](https://github.com/spacingmind/smind/issues/818)) ([73123c5](https://github.com/spacingmind/smind/commit/73123c592df3f05b7d47821dd6a0622236829072))
* **mobile:** steward review rows, review screen, permission rule line and read-only policy screen (S3b) ([#801](https://github.com/spacingmind/smind/issues/801)) ([53313b9](https://github.com/spacingmind/smind/commit/53313b90e51911f26f91c11d8c2eee6d1e5942ee))
* **permissions:** elide heredoc bodies from permission details and tool_call events (reveal step 2) ([#810](https://github.com/spacingmind/smind/issues/810)) ([5c60c67](https://github.com/spacingmind/smind/commit/5c60c67ef9a1baf2ef6395b16f88a956290dc662))
* **permissions:** human-only heredoc reveal RPCs, audit rows and smind permission show --reveal (reveal step 3) ([#813](https://github.com/spacingmind/smind/issues/813)) ([9a1c526](https://github.com/spacingmind/smind/commit/9a1c52643af5d1537b04687b001de378de29edc9))
* **permissions:** scrub echoed heredoc bodies from tool results at the client boundary (reveal F1) ([#816](https://github.com/spacingmind/smind/issues/816)) ([5228e09](https://github.com/spacingmind/smind/commit/5228e09f3e813631663f37fc01ae37706ef2b0f8))
* **plugins:** plugin-contributed ACP providers, manifest and registry (Wave D PD1) ([#812](https://github.com/spacingmind/smind/issues/812)) ([201b28c](https://github.com/spacingmind/smind/commit/201b28cac0b6baacd6d0e066728bb73476de0b00))
* **plugins:** scrubbed, confined launch of plugin providers (Wave D PD2a) ([#815](https://github.com/spacingmind/smind/issues/815)) ([940f46e](https://github.com/spacingmind/smind/commit/940f46e930b5eb804508103520cc70d8647731b3))
* **web:** demo mode, the real UI against a scripted in-browser daemon (ADR-0051) ([#797](https://github.com/spacingmind/smind/issues/797)) ([2e26909](https://github.com/spacingmind/smind/commit/2e269093825f4fe6e4d98dde786403ab5b07a847))
* **web:** reveal elided heredoc bodies on the approval card and the timeline tool card (reveal step 4) ([#814](https://github.com/spacingmind/smind/issues/814)) ([723e3c6](https://github.com/spacingmind/smind/commit/723e3c628a46af02e75efc20c7292e0daabf00c4))
* **web:** the demo tells the landing hero's nine tasks (scenario v2) ([#799](https://github.com/spacingmind/smind/issues/799)) ([aff5166](https://github.com/spacingmind/smind/commit/aff5166984a7593afa9953e7b53949ea6ee05ad7))


### Bug Fixes

* **permissions:** a heredoc reveal is refused when its audit row cannot be written ([#817](https://github.com/spacingmind/smind/issues/817)) ([ddf8e8b](https://github.com/spacingmind/smind/commit/ddf8e8bbb40d7839a660de9cc0fd28b8b02af8e5))
* **permpolicy:** elide heredoc bodies inside nested scans from Normalized and Raw ([#804](https://github.com/spacingmind/smind/issues/804)) ([e24d260](https://github.com/spacingmind/smind/commit/e24d26057c3540f96611301d058f347a8306cf83))
* **permpolicy:** heredoc elision keeps a newline so the card never glues tokens ([#803](https://github.com/spacingmind/smind/issues/803)) ([bce96c8](https://github.com/spacingmind/smind/commit/bce96c8d3ba1e557a8a8ce20b12c1301ae4eedd8))
* **qaframes:** the scratch daemon never downloads a Go toolchain into its temp HOME ([#811](https://github.com/spacingmind/smind/issues/811)) ([373c4a3](https://github.com/spacingmind/smind/commit/373c4a3a4f4f73a25228a2107395a5d8d0e0b886))
* **steward:** real seat cost in the review row, verdict param renamed to submission with caps in the schema ([#807](https://github.com/spacingmind/smind/issues/807)) ([2178979](https://github.com/spacingmind/smind/commit/217897974accaea9f03d105a50f265854a6aae7f))

## [0.17.0](https://github.com/spacingmind/smind/compare/v0.16.0...v0.17.0) (2026-11-01)


### Features

* deliverable cards, Open in app, Download (office mode O5) ([#756](https://github.com/spacingmind/smind/issues/756)) ([9e7b33c](https://github.com/spacingmind/smind/commit/9e7b33c39d0b8782796b1887e821386583f3c37b))
* **docs-site:** match the product site's style and refresh public docs for 0.17 ([#794](https://github.com/spacingmind/smind/issues/794)) ([df4aa07](https://github.com/spacingmind/smind/commit/df4aa073fffa563cefd5c2bad0479a85fca3d40d))
* **docs-site:** og:image social card and Lighthouse fixes ([#707](https://github.com/spacingmind/smind/issues/707)) ([41bfbf8](https://github.com/spacingmind/smind/commit/41bfbf8068c96143aacdf53202806c72b736016c))
* **docs:** publish public-docs as a static site with SEO and GEO ([#683](https://github.com/spacingmind/smind/issues/683)) ([7f967d4](https://github.com/spacingmind/smind/commit/7f967d4c50055b66e31c5a100d679fcb374de892))
* **files:** binary-safe file.stat / file.readRange and daemon.info.files (office mode O3) ([#742](https://github.com/spacingmind/smind/issues/742)) ([6f0c931](https://github.com/spacingmind/smind/commit/6f0c93174d6afa148944887e30a28adb3b09a5d5))
* **fleet:** callee read handlers, provenance and audit (ADR-0048 F2a) ([#739](https://github.com/spacingmind/smind/issues/739)) ([c5ab020](https://github.com/spacingmind/smind/commit/c5ab020a42e38d28f7bf200b75041b5018521de3))
* **fleet:** callee write path, per-origin budgets and wall limit (ADR-0048 F3a) ([#747](https://github.com/spacingmind/smind/issues/747)) ([b11fb55](https://github.com/spacingmind/smind/commit/b11fb55bd01944b5a89d8377478463b8ba5702ca))
* **fleet:** caller client, CLI and MCP read of connected hosts (ADR-0048 F2b) ([#740](https://github.com/spacingmind/smind/issues/740)) ([fa23370](https://github.com/spacingmind/smind/commit/fa23370f6397315a9845c5024e37cc040c79e631))
* **fleet:** caller watches and MCP write tools (ADR-0048 F3b) ([#748](https://github.com/spacingmind/smind/issues/748)) ([2b2b2a1](https://github.com/spacingmind/smind/commit/2b2b2a1e9fee8e5f00b868d1776397e0036c88ed))
* **fleet:** capability routing by host labels (ADR-0048 F5) ([#751](https://github.com/spacingmind/smind/issues/751)) ([412f16b](https://github.com/spacingmind/smind/commit/412f16b38ad84f3ca3026c1ce15030cbca6a1dd0))
* **fleet:** hello, transports, pairing and smind host CLI (ADR-0048 F1b) ([#729](https://github.com/spacingmind/smind/issues/729)) ([635b749](https://github.com/spacingmind/smind/commit/635b749a3fb637561f6b864fc1aeccc7708e03c7))
* **fleet:** host audit view: smind host audit, fleet.host.audit and an Activity row (AC14) ([#763](https://github.com/spacingmind/smind/issues/763)) ([46d8c48](https://github.com/spacingmind/smind/commit/46d8c485bd13a2ee05b3d69f60be193a732a453a))
* **fleet:** host identity, registry, store tables and config (ADR-0048 F1a) ([#723](https://github.com/spacingmind/smind/issues/723)) ([bfb53c5](https://github.com/spacingmind/smind/commit/bfb53c5bfddcdd46427a8e1ec0d8733a08cbcf11))
* **fleet:** Hosts settings page, host inbox rows and mobile approval (ADR-0048 F1c) ([#727](https://github.com/spacingmind/smind/issues/727)) ([d898513](https://github.com/spacingmind/smind/commit/d8985130204c771fc9e8700c1f9bf878dac30614))
* **fleet:** the task tree across hosts and the host chip (ADR-0048 F4) ([#749](https://github.com/spacingmind/smind/issues/749)) ([b1d0d5d](https://github.com/spacingmind/smind/commit/b1d0d5d2f1dcfbc3a5a18062d217599b4c49f140))
* **gate:** picker gate reasons, daemon derivation, provider.list gate/modelGates and typed refusal (PR1) ([#770](https://github.com/spacingmind/smind/issues/770)) ([a5f22fb](https://github.com/spacingmind/smind/commit/a5f22fb6e1fbe4fe986150c1446ed38ea52c9ff4))
* **inbox,cmd:** run failure classes in the inbox, MCP routing text, CLI text and exit code 7 ([#769](https://github.com/spacingmind/smind/issues/769)) ([7d30a9a](https://github.com/spacingmind/smind/commit/7d30a9a93b18a7192025a2d7f67483bad0e9f380))
* **inbox:** steward review rows, review card, permission policy line and policy page (S3a) ([#784](https://github.com/spacingmind/smind/issues/784)) ([cca3c72](https://github.com/spacingmind/smind/commit/cca3c72ee034dc497f5446fc5d6dff28e5a15273))
* **mobile:** new-task picker shows gate reasons: label suffix, notice line, hard gates blocked, advisory warn ([#778](https://github.com/spacingmind/smind/issues/778)) ([530ad24](https://github.com/spacingmind/smind/commit/530ad24685008fd7b9d1952c94a145f983f011cd))
* **permpolicy:** parse powershell/pwsh -Command and cmd /c payloads like sh -c ([#743](https://github.com/spacingmind/smind/issues/743)) ([cfbe754](https://github.com/spacingmind/smind/commit/cfbe75496ded8c686e0b1d269353aecf24aeaa5f))
* **permpolicy:** real Windows path support, no on-Windows gate ([#720](https://github.com/spacingmind/smind/issues/720)) ([9ba7063](https://github.com/spacingmind/smind/commit/9ba7063cadc6bffbb6fe5de63ffe2b4251c81e90))
* **permpolicy:** steward seat S1 - permission policy engine, floor and audit (ADR-0047) ([#713](https://github.com/spacingmind/smind/issues/713)) ([114a0e4](https://github.com/spacingmind/smind/commit/114a0e43ce1fc7ff0b3fd5dc16dd33312e804cef))
* **plugins:** declarative UI view schema ui:1, panel contributions and plugin.view (Wave C PC1) ([#712](https://github.com/spacingmind/smind/issues/712)) ([5fc5a34](https://github.com/spacingmind/smind/commit/5fc5a34a9acf8486a5c97a6513dbba98fabdeb05))
* **providers:** claude-code recipe catalog, addFromRecipe and vendor rate-limit profiles ([#699](https://github.com/spacingmind/smind/issues/699)) ([9a9d57b](https://github.com/spacingmind/smind/commit/9a9d57bf1ef775f6f5e4dfe664a82fbe096fd8a4))
* **providers:** Codex endpoint instances (OpenAI Responses-compatible) ([#694](https://github.com/spacingmind/smind/issues/694)) ([dad23d2](https://github.com/spacingmind/smind/commit/dad23d2f31a440c56e63fe216bf159beb3d00f7c))
* **providers:** generalise the provider registry (instance overlay, any-harness extends) and point Kimi at Kimi Code ([#691](https://github.com/spacingmind/smind/issues/691)) ([e0dbf13](https://github.com/spacingmind/smind/commit/e0dbf13edb6f541439a67a172f382004d917cf19))
* **providers:** native ACP providers OpenCode, Copilot, Cline, Goose and Cursor as registry data ([#696](https://github.com/spacingmind/smind/issues/696)) ([3823067](https://github.com/spacingmind/smind/commit/3823067aa08c83e8587a4410df26beb6548d5b6a))
* **providers:** provider.updateInstance, edit an instance's models, tools and inherit toggle (PR7) ([#719](https://github.com/spacingmind/smind/issues/719)) ([24dd399](https://github.com/spacingmind/smind/commit/24dd399f71001b032f13460351f99a2558556126))
* **providers:** run chat-completions-only vendors through an OpenCode instance ([#750](https://github.com/spacingmind/smind/issues/750)) ([e7c8cc7](https://github.com/spacingmind/smind/commit/e7c8cc7135efbfed240eb8e7bc8d93b88cba3292))
* **providers:** typed provider env and write-only provider secret store ([#695](https://github.com/spacingmind/smind/issues/695)) ([600e45d](https://github.com/spacingmind/smind/commit/600e45d05a17265795d4bca8c306bd3aef4b1c17))
* **quota:** Z.AI GLM plan-usage meter for provider instances ([#714](https://github.com/spacingmind/smind/issues/714)) ([f0729e5](https://github.com/spacingmind/smind/commit/f0729e5901743d826f9fd3f11fa524800eac0213))
* **runs:** I reset my quota - clear a provider cooldown (RPC, CLI, web) ([#700](https://github.com/spacingmind/smind/issues/700)) ([be14c52](https://github.com/spacingmind/smind/commit/be14c5273f2586d4a3fa0c043d4aa5750942603e))
* **runs:** run failure classes with a next action (detection, wire, migration, retry policy) ([#766](https://github.com/spacingmind/smind/issues/766)) ([bd692e7](https://github.com/spacingmind/smind/commit/bd692e7d5b7e53b978f48e3edaef7e896a77b369))
* **scratch:** per-task scratch dir, shared caches and cleanup on archive/delete ([#708](https://github.com/spacingmind/smind/issues/708)) ([9f5f6bf](https://github.com/spacingmind/smind/commit/9f5f6bfeb9e33e5d39169afba54cd82553a65e2e))
* **steward:** read-only review seat and review loop (S2, ADR-0047) ([#764](https://github.com/spacingmind/smind/issues/764)) ([8056d2e](https://github.com/spacingmind/smind/commit/8056d2e1b09911d3c42b09db4096d9fd604d1895))
* **web:** concise tool cards, office greeting and suggested prompts (office mode O2) ([#758](https://github.com/spacingmind/smind/issues/758)) ([75c1545](https://github.com/spacingmind/smind/commit/75c1545cefeb592338e061a88776d2250045ae6f))
* **web:** declarative plugin UI renderer, plugin tab, sidebar and palette (Wave C PC2) ([#721](https://github.com/spacingmind/smind/issues/721)) ([4147f7c](https://github.com/spacingmind/smind/commit/4147f7c5446318812b8567616b31837c71b57bf2))
* **web:** Hosts labels editor (Labels row and Edit labels dialog) ([#779](https://github.com/spacingmind/smind/issues/779)) ([401f7a3](https://github.com/spacingmind/smind/commit/401f7a309d1c18410cd50d447d9fa7337929c880))
* **web:** Hosts page polish, row cards and direction rows (ADR-0048 F1c follow-up) ([#741](https://github.com/spacingmind/smind/issues/741)) ([06791d1](https://github.com/spacingmind/smind/commit/06791d1e2bd0753b8c45d069a3476985377eccf8))
* **web:** PDF preview in the file tab, sandboxed pdf.js viewer (office mode O4) ([#752](https://github.com/spacingmind/smind/issues/752)) ([7c1e0e0](https://github.com/spacingmind/smind/commit/7c1e0e0018939f61b951cef062833baa16457ca6))
* **web:** picker gate reasons per provider and model, hard gates block and advisory gates warn (PR3) ([#774](https://github.com/spacingmind/smind/issues/774)) ([faf785f](https://github.com/spacingmind/smind/commit/faf785f3bcccdeb297d878ee118ce025c625fbb1))
* **web:** provider UI, add from recipe, key rows, recipe badges (providers epic PR6) ([#710](https://github.com/spacingmind/smind/issues/710)) ([1a045ed](https://github.com/spacingmind/smind/commit/1a045ed7658e17eed4a6a4af43748e76f8146e80))
* **web:** remove the terminal toolbar, tab close ends the session ([#724](https://github.com/spacingmind/smind/issues/724)) ([08b17af](https://github.com/spacingmind/smind/commit/08b17afa34f2678f609931aa7de1ff994ff0f913))
* **web:** run failure classes in the UI (error card, footer, task row, inbox, sign-in deep link) ([#772](https://github.com/spacingmind/smind/issues/772)) ([728ddc5](https://github.com/spacingmind/smind/commit/728ddc52a0e0b02b208264ae7c3c3078f91c87dc))
* **web:** Settings &gt; General scratch space card: usage and clean up ([#781](https://github.com/spacingmind/smind/issues/781)) ([5c557f8](https://github.com/spacingmind/smind/commit/5c557f8a00cf8a059b3485bffc1d2393525e0696))
* **web:** terminal inset and a bottom touch Copy/Paste row above the keyboard ([#726](https://github.com/spacingmind/smind/issues/726)) ([7458bc6](https://github.com/spacingmind/smind/commit/7458bc620cc4c1ae94518c5a9f1e154db071f5db))
* **web:** Reference parity stage 3a, settings page shell and row cards ([#698](https://github.com/spacingmind/smind/issues/698)) ([06ce66e](https://github.com/spacingmind/smind/commit/06ce66ea3e6b682b58a4a9027b47f32cbe27e16a))
* **web:** Reference parity stage 3b, light shell frame and sidebar quick actions ([#703](https://github.com/spacingmind/smind/issues/703)) ([43aa283](https://github.com/spacingmind/smind/commit/43aa28321c3c06d8555ce6ca7d1317bf290b9762))
* **web:** Reference parity stage 3c, composer and home landing ([#711](https://github.com/spacingmind/smind/issues/711)) ([5c1f9b7](https://github.com/spacingmind/smind/commit/5c1f9b730c2395db8e5d7d538ed19dadf16e3d2c))
* **web:** Reference parity stage 3d, command palette and dialog/menu anatomy ([#716](https://github.com/spacingmind/smind/issues/716)) ([beaf283](https://github.com/spacingmind/smind/commit/beaf2835036eab7d86db6a8c8f6266735974dc99))
* **web:** Reference parity stage 3e, timeline plan card and tool cards ([#722](https://github.com/spacingmind/smind/issues/722)) ([546b9e9](https://github.com/spacingmind/smind/commit/546b9e9b5cde61c835a5cabb8962e79dd1512ab6))
* **web:** Reference parity stage 5, desktop back/forward chrome ([#725](https://github.com/spacingmind/smind/issues/725)) ([50e3554](https://github.com/spacingmind/smind/commit/50e3554775bc26ba8315d204510f045c983a04f1))
* **web:** Reference parity stage 6, welcome greeting, send on Enter, landing chips, empty sidebar ([#728](https://github.com/spacingmind/smind/issues/728)) ([d631df2](https://github.com/spacingmind/smind/commit/d631df210e70b78f3fd9949b5ff51e001523a7ed))
* **web:** Reference parity stage 7, Automations page, off-state explainer, task chip ([#759](https://github.com/spacingmind/smind/issues/759)) ([a021d19](https://github.com/spacingmind/smind/commit/a021d19f6f90e589f806b881c2cafb81b72961c1))
* **web:** Reference Stage 1 tokens, typed name map and drift test ([#693](https://github.com/spacingmind/smind/issues/693)) ([cafd8a3](https://github.com/spacingmind/smind/commit/cafd8a3bec70fbd7e7b82b60ea71e41bc02bfc3f))


### Bug Fixes

* **config:** updateInstance no longer rejects hand-written env values that need cleaning ([#733](https://github.com/spacingmind/smind/issues/733)) ([1f483f9](https://github.com/spacingmind/smind/commit/1f483f9dad0f103f97047514297186f22fd07c3a))
* **desktop:** serve the sandboxed PDF viewer's two static files without the cookie gate ([#755](https://github.com/spacingmind/smind/issues/755)) ([9a7269c](https://github.com/spacingmind/smind/commit/9a7269c0152bc46dc96249e3b07bbdcc59e9de46))
* **e2e:** J19 accepts the Windows PowerShell prompt (ends in &gt;) ([#789](https://github.com/spacingmind/smind/issues/789)) ([141220d](https://github.com/spacingmind/smind/commit/141220ddd4bc0734defe8989469af7a5ae281700))
* **e2e:** spawn and kill the daemon correctly on Windows (no console popups, no leaked daemon) ([#788](https://github.com/spacingmind/smind/issues/788)) ([45fc233](https://github.com/spacingmind/smind/commit/45fc233c235b5d0b7e4399395786c0dd4174a661))
* **e2e:** use the workspace TypeScript ^5.9 so the UI typecheck stays green ([#786](https://github.com/spacingmind/smind/issues/786)) ([3e41cbb](https://github.com/spacingmind/smind/commit/3e41cbb2da85f4a3741b7223d0f48a7cf8a39c9c))
* **files:** refuse UNC, device and drive-relative paths in resolveInRoot ([#746](https://github.com/spacingmind/smind/issues/746)) ([29a97ae](https://github.com/spacingmind/smind/commit/29a97ae9fd87899e56f28bbc8802a2c67de33478))
* **fleet,relay:** record approval before publishing connected; wait on transitions, not timing, in three flaky tests ([#775](https://github.com/spacingmind/smind/issues/775)) ([05ed062](https://github.com/spacingmind/smind/commit/05ed06233864beb09eee717a0b24edbf17888bdd))
* **mcp:** validation_verdict_submit accepts a normal verdict object ([#706](https://github.com/spacingmind/smind/issues/706)) ([b744739](https://github.com/spacingmind/smind/commit/b7447399e7b095f8093fc747d7f4281d1cfa0439))
* **mobile:** show a failed run's error once, plainly, behind a Details toggle ([#687](https://github.com/spacingmind/smind/issues/687)) ([2014011](https://github.com/spacingmind/smind/commit/20140119a263a818219f9903ffc5e0763987a2cc))
* **permpolicy:** a heredoc with an invalid-UTF-8 tag escalates and is redacted, never leaked ([#745](https://github.com/spacingmind/smind/issues/745)) ([4a4ff3c](https://github.com/spacingmind/smind/commit/4a4ff3c54904d2c8deb2431c20f1cfe801648f21))
* **permpolicy:** keep the policy engine off on Windows until path support lands ([#717](https://github.com/spacingmind/smind/issues/717)) ([24c8621](https://github.com/spacingmind/smind/commit/24c8621e041b2f59bf5eeb4075cfa355748cd7e3))
* **readiness:** checker false positives and negatives from dogfooding ([#709](https://github.com/spacingmind/smind/issues/709)) ([a0e6986](https://github.com/spacingmind/smind/commit/a0e6986a5d6f5f4f9569026d2aa8e387a789d107))
* shared fsutil.IsLink so Windows junctions are refused at every link check ([#738](https://github.com/spacingmind/smind/issues/738)) ([cd2cb6e](https://github.com/spacingmind/smind/commit/cd2cb6e9d3a5e5fb5e9546e54f1c0196e44b6a72))
* **skills:** refuse Windows junctions like symlinks; symlink-dependent tests skip loudly without privilege ([#736](https://github.com/spacingmind/smind/issues/736)) ([1c5e7e9](https://github.com/spacingmind/smind/commit/1c5e7e9a5ea51a94a960683891d877f5d960acd0))
* **terminal:** give the PTY shell a session and controlling tty so Ctrl+C works ([#731](https://github.com/spacingmind/smind/issues/731)) ([e47d3ea](https://github.com/spacingmind/smind/commit/e47d3ea9e0db9478bfdb52c3812f9f9f4b045ef5))
* **web,mobile:** hide the Detailed toggle with nothing to reveal; name the zone of a parsed reset time ([#688](https://github.com/spacingmind/smind/issues/688)) ([bd95120](https://github.com/spacingmind/smind/commit/bd95120e5cd1f492dc9a732534ba8666c381b091))
* **web:** 390px dialogs mount outside the sidebar sheet, picker/diff/invite layout, chip and restart line ([#768](https://github.com/spacingmind/smind/issues/768)) ([a542761](https://github.com/spacingmind/smind/commit/a542761b14d5cdbb5ca193d094dfb961f2a31537))
* **web:** AA contrast tokens for muted and warning text ([#776](https://github.com/spacingmind/smind/issues/776)) ([e3a046b](https://github.com/spacingmind/smind/commit/e3a046b27ebc03ce984c74760ba9c5808a182255))
* **web:** AA status text tokens and muted zero diff counts; pin the e2e sidebar diff counts ([#791](https://github.com/spacingmind/smind/issues/791)) ([57ca7d7](https://github.com/spacingmind/smind/commit/57ca7d7d9a96f4eb4dc867043fc21adad5d02a16))
* **web:** diff chip opens the Diff tab, one Terminal tab, archived selected task leaves the pane ([#765](https://github.com/spacingmind/smind/issues/765)) ([d7d3c36](https://github.com/spacingmind/smind/commit/d7d3c366310adfdb0fb204d37d9ae89f6274879f))
* **web:** inbox Open task, ACP diff render, task not found, daemon unreachable Retry, composer focus, token redaction ([#771](https://github.com/spacingmind/smind/issues/771)) ([ea7aa1f](https://github.com/spacingmind/smind/commit/ea7aa1f234790689a6d1daf91dbd277230ace024))
* **web:** Jump to latest pill in its own row, explorer order, palette Open settings, picker reasons, tap targets, focus rings ([#773](https://github.com/spacingmind/smind/issues/773)) ([f9ec671](https://github.com/spacingmind/smind/commit/f9ec67139fa880e5ee32a9d5c138f5481888f8f0))
* **web:** one unknown event topic no longer costs the browser every live event ([#735](https://github.com/spacingmind/smind/issues/735)) ([e05c989](https://github.com/spacingmind/smind/commit/e05c9894b9ee162548a65ed23d89d3f6d15a7d59))
* **web:** recipe instance detail shows key status, not a CLI login ([#715](https://github.com/spacingmind/smind/issues/715)) ([be65f2b](https://github.com/spacingmind/smind/commit/be65f2b2878137087022f383636b53df2c23b0bb))
* **web:** show a failed run's error once, plainly, with one local reset time ([#686](https://github.com/spacingmind/smind/issues/686)) ([5de3b6c](https://github.com/spacingmind/smind/commit/5de3b6ca7a5a1f20c84e05e09b4f4e6cd6a7f308))

## [0.16.0](https://github.com/spacingmind/smind/compare/v0.15.0...v0.16.0) (2026-10-27)

### Upgrade notes

* **automations** (ADR-0044) and **plugins** (ADR-0042 Wave A+B) ship switched off: `automations.enabled` and `plugins.enabled` are `false` and can only be turned on in `config.yaml`; plugin management needs a loopback connection unless `plugins.allowRemoteManage` is set.
* **orchestration:** the seeded role pack now has a `validator` seat instead of `reviewer` (ADR-0045). Seeding never touches existing profiles: add the seat with `smind profile seed roles` and delete an old `reviewer` yourself if you want.
* **mobile push:** stall alerts arrive only after the phone re-registers for push.
* **claude-native on Windows:** the deny rules for smind's own secrets are written in the CLI's POSIX path form (`/c/...`); not yet verified against a real Windows `claude`.


### Features

* **automation:** GitHub workflow_run source by polling gh under the forge budget (ADR-0044 PR 2) ([#657](https://github.com/spacingmind/smind/issues/657)) ([03882a9](https://github.com/spacingmind/smind/commit/03882a903d774c7ac3588b87dcd14f5438d5165d))
* **automation:** pilot example, live isolated-daemon proof and two fixes (ADR-0044 PR 4) ([#663](https://github.com/spacingmind/smind/issues/663)) ([3671710](https://github.com/spacingmind/smind/commit/3671710d5baacd5a6cbc5e6bd1a9d65722461b60))
* **automation:** signal-to-task engine, rails, RPCs and CLI (ADR-0044 PR 1) ([#653](https://github.com/spacingmind/smind/issues/653)) ([5234c1d](https://github.com/spacingmind/smind/commit/5234c1d5d8d08e35e2c2dfe75b0c4a7ceca9ac7d))
* **inbox:** derived Human inbox read model, RPCs and inbox.changed (ADR-0045 P3) ([#665](https://github.com/spacingmind/smind/issues/665)) ([cf29c05](https://github.com/spacingmind/smind/commit/cf29c05942b30d662f452696fbd1c46323c6ceea))
* **mobile:** Human inbox screen, Tasks-header entry and live badge ([#671](https://github.com/spacingmind/smind/issues/671)) ([9244353](https://github.com/spacingmind/smind/commit/92443538e62f4f5ba81ab522fc7610631bf12f0c))
* **mobile:** read-only automations list, history and Pause (ADR-0044 PR 3b) ([#660](https://github.com/spacingmind/smind/issues/660)) ([00c6124](https://github.com/spacingmind/smind/commit/00c61240a271fa39f4b2a5592eef228af0154932))
* **plugins:** plugin-scoped session, events.observe and typed settings (ADR-0042 PB.2) ([#654](https://github.com/spacingmind/smind/issues/654)) ([6d37159](https://github.com/spacingmind/smind/commit/6d371592f2455ff25c265f080d6ca51f60006ea1))
* **plugins:** plugin.call, RPC-backed slash commands and hello-process example (ADR-0042 PB.4) ([#667](https://github.com/spacingmind/smind/issues/667)) ([8a3c021](https://github.com/spacingmind/smind/commit/8a3c021d24ce524d085280d7f7508bc3ee4b24f9))
* **plugins:** run plugin processes: scrubbed env, framed JSON-RPC, supervisor, logs (ADR-0042 PB.1) ([#643](https://github.com/spacingmind/smind/issues/643)) ([08f278b](https://github.com/spacingmind/smind/commit/08f278bc4c0a9b16ddaacfb28b09c503d725ac8a))
* **plugins:** run.beforeStart/run.finished hooks and task.send (ADR-0042 PB.3) ([#661](https://github.com/spacingmind/smind/issues/661)) ([4dbfce3](https://github.com/spacingmind/smind/commit/4dbfce317db269d04a59e1a149e734dbc5cc1523))
* **push:** an auto-pause with no task is pushed and opens the automation (ADR-0044 question 7) ([#669](https://github.com/spacingmind/smind/issues/669)) ([a197ee0](https://github.com/spacingmind/smind/commit/a197ee01d650b52df4eb2230338a92dfd459de7c))
* **push:** notify when an automation auto-pauses (ADR-0044 question 7) ([#664](https://github.com/spacingmind/smind/issues/664)) ([6a073e4](https://github.com/spacingmind/smind/commit/6a073e47dc560b9d956749272d291954e606621b))
* **validation:** contract, verdict and merge-ready model with RPCs and CLI (ADR-0045 P1) ([#659](https://github.com/spacingmind/smind/issues/659)) ([052fb22](https://github.com/spacingmind/smind/commit/052fb2239456d229eace950bdc865f44808401f8))
* **validation:** QA frame harness as the validator's bundled skill (ADR-0045 Q11) ([#677](https://github.com/spacingmind/smind/issues/677)) ([d444e6d](https://github.com/spacingmind/smind/commit/d444e6def59723fbb0cb495cf757af52e14bca4a))
* **validation:** validator seat, request flow and verdict wiring ([#662](https://github.com/spacingmind/smind/issues/662)) ([436a0f6](https://github.com/spacingmind/smind/commit/436a0f6136fbf3798fbcc8cb35118b4dec7a1681))
* **web:** Human inbox page, sidebar badge and live updates ([#670](https://github.com/spacingmind/smind/issues/670)) ([bdb9e43](https://github.com/spacingmind/smind/commit/bdb9e435f50dc21f60316b4c0659eefff5145010))
* **web:** Settings -&gt; Automations with run history (ADR-0044 PR 3a) ([#658](https://github.com/spacingmind/smind/issues/658)) ([fffef9b](https://github.com/spacingmind/smind/commit/fffef9b88c9bc625a898f43d57499e3e6ecfcb64))
* **workspace:** agent-readiness check (RPC, CLI, web panel) ([#678](https://github.com/spacingmind/smind/issues/678)) ([b8bee67](https://github.com/spacingmind/smind/commit/b8bee6731f6501fbad4124b4610676d9584133e9))


### Bug Fixes

* **config:** use absolute temp dirs for provider env paths in tests on Windows ([#651](https://github.com/spacingmind/smind/issues/651)) ([a9e2b13](https://github.com/spacingmind/smind/commit/a9e2b13e7227955d5e34355d08b434aa0e05f444))
* **devharness:** seed-live waits until the agent is in its scenario (flaky queue-interrupt test) ([#666](https://github.com/spacingmind/smind/issues/666)) ([4592e88](https://github.com/spacingmind/smind/commit/4592e88f16627bcf4a327df801658aa934da0f93))
* **learning:** make probe/export/loads tests and the arm diff work on Windows ([#649](https://github.com/spacingmind/smind/issues/649)) ([913ed8a](https://github.com/spacingmind/smind/commit/913ed8ae7912da61cdaeb591716f1969acc88284))
* **mobile:** accept and subscribe to stalled pushes ([#668](https://github.com/spacingmind/smind/issues/668)) ([d68fd0a](https://github.com/spacingmind/smind/commit/d68fd0a0f5e2b9218f22faafc28ddc8906a23575))
* **plugins:** stop the plugin process before swapping its directory (Windows rename failure) ([#679](https://github.com/spacingmind/smind/issues/679)) ([2322ba9](https://github.com/spacingmind/smind/commit/2322ba9dfd57792d207564b21adfeef14121a810))
* **qaframes:** portable test fixtures on Windows; supervisor kill test on all OSes ([#681](https://github.com/spacingmind/smind/issues/681)) ([95d20b3](https://github.com/spacingmind/smind/commit/95d20b3838023ea5d8e9576866dc7d69201eea31))
* **repo:** check text files out with LF on Windows ([#644](https://github.com/spacingmind/smind/issues/644)) ([c5dba60](https://github.com/spacingmind/smind/commit/c5dba60bdd7bb52979ae15f08a8f0d22a7fef47e))
* **routing:** on equal timestamps the later routing decision wins ([#648](https://github.com/spacingmind/smind/issues/648)) ([ef4a341](https://github.com/spacingmind/smind/commit/ef4a341f92423f47579d57bee0f29aba8846580a))
* **runs:** bump claude-agent-sdk-go to v0.4.2 and use its exit status ([#640](https://github.com/spacingmind/smind/issues/640)) ([b7d5959](https://github.com/spacingmind/smind/commit/b7d5959e194f82611a02904dd974327d73431f68))
* **runs:** make the unpinned-model and cli-exit tests Windows-safe ([#650](https://github.com/spacingmind/smind/issues/650)) ([49d7a95](https://github.com/spacingmind/smind/commit/49d7a95698eb55f4fcc37419768eb48ee30a5c95))
* **secretdeny:** write deny-rule paths in the CLI's POSIX form on Windows ([#645](https://github.com/spacingmind/smind/issues/645)) ([e6510e9](https://github.com/spacingmind/smind/commit/e6510e9e6842e77a2936e538aee74f53f9ead1e6))
* **smind:** isolate USERPROFILE as well as HOME in learning CLI tests ([#647](https://github.com/spacingmind/smind/issues/647)) ([382174f](https://github.com/spacingmind/smind/commit/382174f538c9634bb1547bb75a4a4ed3ed9c52d5))
* **taskrunner:** make two claude-native tests Windows-safe ([#646](https://github.com/spacingmind/smind/issues/646)) ([5562c06](https://github.com/spacingmind/smind/commit/5562c06680228393f81af28766fa6f9d639833a1))
* **validation:** scope check no longer rewrites the lead's index, names what changed; fix the seat test's baseline race ([#674](https://github.com/spacingmind/smind/issues/674)) ([d9d9bbc](https://github.com/spacingmind/smind/commit/d9d9bbcdbace1940e3ef7783eed2876ac09a4ca4))
* **wsapi:** publish forge.status before releasing the status read ([#655](https://github.com/spacingmind/smind/issues/655)) ([7e32c58](https://github.com/spacingmind/smind/commit/7e32c5881c2854959f1435815d461fbc5ff70c7d))
* **wsapi:** use absolute temp paths in provider env tests on Windows ([#641](https://github.com/spacingmind/smind/issues/641)) ([a3994aa](https://github.com/spacingmind/smind/commit/a3994aa41cc5450df62af30d247c1e94ec016d16))

## [0.15.0](https://github.com/spacingmind/smind/compare/v0.14.0...v0.15.0) (2026-10-25)

### ⚠ BREAKING CHANGES

* **runs:** a claude-native run always passes an explicit `--model`; with no requested, profile or `providers.claude-native.defaultModel` model the run is refused with `no_model` instead of silently using the CLI's own default. Set `providers.claude-native.defaultModel` before upgrading if any client sends without a model ([#633](https://github.com/spacingmind/smind/issues/633)).
* **orchestration:** the seeded role pack is now `lead`, `peer-sonnet` and `reviewer`; the `supervisor`, `supervisor-sonnet` and `peer-glm` seats are no longer seeded, and the `lead`/`peer-sonnet` instructions changed. Seeding never touches profiles that already exist: delete the old seats or update them with `smind profile edit` to adopt the new role pack ([#617](https://github.com/spacingmind/smind/issues/617)).
* **providers:** provider ids are plain strings in the wire catalogs (`provider.list` is the source); custom ACP providers and provider instances come from `providers.custom` ([#627](https://github.com/spacingmind/smind/issues/627), [#628](https://github.com/spacingmind/smind/issues/628)).
* **web:** per-run and per-chat cost chips are gone; costs live in Settings → Usage, labelled "≈ API price" for subscription logins ([#608](https://github.com/spacingmind/smind/issues/608)).


### Features

* ≈ marker on an inferred rate-limit reset time (web, mobile, CLI) ([#600](https://github.com/spacingmind/smind/issues/600)) ([5e2d98f](https://github.com/spacingmind/smind/commit/5e2d98f025dcabe6db7137e09715e8e43626325c))
* agent git-operation approval rules on the permission card (G13) ([#595](https://github.com/spacingmind/smind/issues/595)) ([bf7285b](https://github.com/spacingmind/smind/commit/bf7285bf627e39509dbd01fa07f30cfca9b973ea))
* **archive:** look up a squash-merged PR on demand for tasks with no stored PR (ADR-0039 O6) ([#599](https://github.com/spacingmind/smind/issues/599)) ([a400c4a](https://github.com/spacingmind/smind/commit/a400c4ab1d1bb3dcfbf6c5a5ac793048786cad2c))
* **attach:** fetch PR/issue attachments at accept time through forge.Provider (ADR-0038 PR 5b) ([#479](https://github.com/spacingmind/smind/issues/479)) ([cec6c63](https://github.com/spacingmind/smind/commit/cec6c637d0be2c7a758d0ead820d2422ba1a2d03))
* **attach:** native image delivery and claude-agent-sdk-go v0.4.0 (ADR-0038 PR 3) ([#473](https://github.com/spacingmind/smind/issues/473)) ([5b9b0ca](https://github.com/spacingmind/smind/commit/5b9b0ca9510c69dd9166492899109823004e9c5f))
* built-in smind MCP entry for seat runs, run identity and a fail-closed method allowlist (ADR-0041 S2b) ([#565](https://github.com/spacingmind/smind/issues/565)) ([d0cd6c4](https://github.com/spacingmind/smind/commit/d0cd6c4a40cad688c790edee205f1a81f37f76e1))
* child tasks branch from the parent (G18) ([#610](https://github.com/spacingmind/smind/issues/610)) ([fbe6834](https://github.com/spacingmind/smind/commit/fbe6834751e3a69556dc0f8203d328f691fedf28))
* child updates in the timeline, queue strip and task runs (ADR-0041 N3) ([#558](https://github.com/spacingmind/smind/issues/558)) ([c4e80b9](https://github.com/spacingmind/smind/commit/c4e80b9468d66b989201a5322c9cb10ea60737c1))
* **cli:** quiet run output (hide raw, one-line auto-accept), note honours defaultModel ([#500](https://github.com/spacingmind/smind/issues/500)) ([8079cf1](https://github.com/spacingmind/smind/commit/8079cf1e4b07c918878fd619670f2625d200c7a2))
* **cli:** read-only archived-task history in task ls, runs and tree ([#618](https://github.com/spacingmind/smind/issues/618)) ([42289cf](https://github.com/spacingmind/smind/commit/42289cf7774fe7a87895e6fb6ecc6b4d87719b3a))
* **cli:** smind profile edit (ADR-0041 S1w) ([#574](https://github.com/spacingmind/smind/issues/574)) ([39cc7b8](https://github.com/spacingmind/smind/commit/39cc7b85140287ec1b51a453127ae86d7c001ed5))
* **cli:** smind status shows the daemon the CLI is talking to ([#509](https://github.com/spacingmind/smind/issues/509)) ([3f03fcc](https://github.com/spacingmind/smind/commit/3f03fcc59b945c27cb62902256d30ce1056f8406))
* **cli:** smind task archive with archive preview, --delete-branch and --force ([#586](https://github.com/spacingmind/smind/issues/586)) ([5193ae8](https://github.com/spacingmind/smind/commit/5193ae8af36b54f0c77d9b5a6fce2b0ccd41298b))
* **cli:** smind task tree ([#578](https://github.com/spacingmind/smind/issues/578)) ([a2d9922](https://github.com/spacingmind/smind/commit/a2d9922629aa5d091907df04048b197cb5886685))
* **cli:** task ls shows PARENT and SETUP; task wait names the task (built entirely inside smind: Supervisor → Lead → 2 Peers) ([#570](https://github.com/spacingmind/smind/issues/570)) ([de8a18e](https://github.com/spacingmind/smind/commit/de8a18e21245497b26aa0ca9b833e890962a48af))
* **cli:** task new --base/--branch/--pr start options ([#494](https://github.com/spacingmind/smind/issues/494)) ([edf2d6d](https://github.com/spacingmind/smind/commit/edf2d6da18402e4a577154bcc1b5b22c742fe664))
* **cli:** task runs shows started, duration, usage, commits and the error cause ([#507](https://github.com/spacingmind/smind/issues/507)) ([f3573d6](https://github.com/spacingmind/smind/commit/f3573d6cd60f7097fe33510adf3abf6b4f988ec0))
* **cli:** task send --detach prints item:&lt;id&gt; for a queued prompt; task wait follows it ([#524](https://github.com/spacingmind/smind/issues/524)) ([34881bd](https://github.com/spacingmind/smind/commit/34881bddc0225ab11806a44b1100da8fbc58ac0e))
* **cli:** task send --detach/--thinking, MODEL column in task runs ([#495](https://github.com/spacingmind/smind/issues/495)) ([e91cfa7](https://github.com/spacingmind/smind/commit/e91cfa7e6ec5951f9b79564441794aaf1c4d25bf))
* **cli:** task send queues by itself while the setup script runs ([#508](https://github.com/spacingmind/smind/issues/508)) ([7e3512e](https://github.com/spacingmind/smind/commit/7e3512e5feeb57c342399c5835b617cb8f6505a4))
* **cli:** task wait &lt;runId&gt; blocks until the run ends, exit code = outcome ([#506](https://github.com/spacingmind/smind/issues/506)) ([733b6d0](https://github.com/spacingmind/smind/commit/733b6d0e0480b7c9f2c271388626dc76bd0d3d0e))
* **config:** per-provider default model (providers.&lt;id&gt;.defaultModel) ([#496](https://github.com/spacingmind/smind/issues/496)) ([93a8c83](https://github.com/spacingmind/smind/commit/93a8c83eb03b45de30c333cb768a94861a1f3195))
* deliver a seat's role instructions to the agent on every spawn (ADR-0041 S2a) ([#564](https://github.com/spacingmind/smind/issues/564)) ([394729f](https://github.com/spacingmind/smind/commit/394729f78507353c7cd94cef82d9a906f9f1e6f7))
* **gitstate:** forge PR poller, PR identity and task.gitRefresh (ADR-0039 G2) ([#503](https://github.com/spacingmind/smind/issues/503)) ([dfdc536](https://github.com/spacingmind/smind/commit/dfdc536fbbe8c9f96e3c77621a5c10ed71b97bd3))
* **gitstate:** task.git status, conflict token, merged verdict and event topic (ADR-0039 G5) ([#482](https://github.com/spacingmind/smind/issues/482)) ([b89c1d2](https://github.com/spacingmind/smind/commit/b89c1d2e8a77322595540a8286e80316b3a89cb0))
* **install:** install.sh --desktop for the un-notarized macOS app, and document it ([#478](https://github.com/spacingmind/smind/issues/478)) ([f6524c8](https://github.com/spacingmind/smind/commit/f6524c8a6673090b2360fb59c5a827c6074c6da9))
* **mobile:** create a task from the phone ([#480](https://github.com/spacingmind/smind/issues/480)) ([e666a22](https://github.com/spacingmind/smind/commit/e666a22012352d658f4545b3b56890e3e98c1563))
* **mobile:** prompt attachments (ADR-0038 mobile half) ([#581](https://github.com/spacingmind/smind/issues/581)) ([6e78a4e](https://github.com/spacingmind/smind/commit/6e78a4e03bb0d2a9b3768b2df8fa1f47f0114f52))
* **mobile:** push logic — decrypt, key store, opt-in registration, tap target (ADR-0040 PR 5) ([#493](https://github.com/spacingmind/smind/issues/493)) ([c344de6](https://github.com/spacingmind/smind/commit/c344de6fd4388cb266e33a745219a4f182d5c47f))
* **mobile:** push native wiring — background task, Notifications row, taps (ADR-0040 PR 6) ([#517](https://github.com/spacingmind/smind/issues/517)) ([7ecd5d8](https://github.com/spacingmind/smind/commit/7ecd5d8aa01d69956667e81be493b992c20fe83e))
* **mobile:** read-only plugin list, prompt commands and themes (ADR-0042 PA.5) ([#636](https://github.com/spacingmind/smind/issues/636)) ([3bc38a1](https://github.com/spacingmind/smind/commit/3bc38a1af80a2d8a98a7f3852febac96c334e800))
* **mobile:** read-only task tree on the task screen (ADR-0041 M1) ([#594](https://github.com/spacingmind/smind/issues/594)) ([cbea73d](https://github.com/spacingmind/smind/commit/cbea73d69c70d835b9626d15c20693d047772914))
* opt-in tree budget, daemon half (ADR-0041 A5) ([#602](https://github.com/spacingmind/smind/issues/602)) ([c6a1071](https://github.com/spacingmind/smind/commit/c6a1071f254dda9a7aa4f19fb7d0f3fbb98ee64a))
* **orchestration:** fold supervisor seats and peer-glm, Lead as single loop, Peer json handoff ([#617](https://github.com/spacingmind/smind/issues/617)) ([b998e70](https://github.com/spacingmind/smind/commit/b998e70b5cccb2918e927888d2b46b532ee30375))
* per-provider launch env (CLAUDE_CONFIG_DIR / CODEX_HOME) in Settings → Providers ([#603](https://github.com/spacingmind/smind/issues/603)) ([5c0e737](https://github.com/spacingmind/smind/commit/5c0e737a64e4e5829f29633cfc26164bc874fd72))
* **plugins:** host foundation, pinned install sources, safe extraction, consent and local-only guards (ADR-0042 PA.1) ([#630](https://github.com/spacingmind/smind/issues/630)) ([69c8908](https://github.com/spacingmind/smind/commit/69c8908ad23060f0d5ef5e880173397c6050d315))
* **plugins:** MCP, skill and profile contributions with owned rows and live propagation (ADR-0042 PA.2) ([#631](https://github.com/spacingmind/smind/issues/631)) ([8ea5d7e](https://github.com/spacingmind/smind/commit/8ea5d7e35abd0265b0d4533d6882023b874a47d6))
* **plugins:** prompt slash commands and themes (ADR-0042 PA.3) ([#634](https://github.com/spacingmind/smind/issues/634)) ([f1e0d8a](https://github.com/spacingmind/smind/commit/f1e0d8aeda2949f7f3a1dad019414f15e534ceda))
* **profiles:** claude-native seats wait out an account limit; the Lead defaults to peer-sonnet ([#577](https://github.com/spacingmind/smind/issues/577)) ([b326d7d](https://github.com/spacingmind/smind/commit/b326d7dd423147bd2e81bfe0e055a2ac8d86ce17))
* **profiles:** Lead and Supervisor never end a turn waiting on a background command ([#584](https://github.com/spacingmind/smind/issues/584)) ([5e301f3](https://github.com/spacingmind/smind/commit/5e301f3ff9f71a58e2ef97fdf06ae767dc634734))
* **providers:** provider registry, providers.custom and provider instances (ADR-0042 Wave 0, daemon) ([#627](https://github.com/spacingmind/smind/issues/627)) ([744b48c](https://github.com/spacingmind/smind/commit/744b48c9f747e3581efdc7e8e88ebc5ba164ea30))
* **push:** daemon wiring — device id, push.* RPCs, notifier, config (ADR-0040 PR 3) ([#499](https://github.com/spacingmind/smind/issues/499)) ([d41d6d3](https://github.com/spacingmind/smind/commit/d41d6d3e10b77ca952813cc6225d8dc9d76939af))
* **push:** internal/push core — seal, registry, Expo sender (ADR-0040 PR 2) ([#487](https://github.com/spacingmind/smind/issues/487)) ([773f0d2](https://github.com/spacingmind/smind/commit/773f0d2d8eab704cccdbfad5d2bb27254b0d4e09))
* **push:** push.test, smind push test, devices PUSH column, homelab guide (ADR-0040 PR 4) ([#520](https://github.com/spacingmind/smind/issues/520)) ([1cd3120](https://github.com/spacingmind/smind/commit/1cd312014eab16e20cb45ee07b0514837f7343d3))
* rate-limit failure in task wait (exit 6), task runs, MCP and task.tree (ADR-0041 R2) ([#546](https://github.com/spacingmind/smind/issues/546)) ([782d3bc](https://github.com/spacingmind/smind/commit/782d3bcfeafd93817e9b14e4328a79c6d3e3ce65))
* **runs:** deny rules for smind's own secrets in claude-native --settings ([#632](https://github.com/spacingmind/smind/issues/632)) ([2780f37](https://github.com/spacingmind/smind/commit/2780f374709fbbd65a01d4cbde2e73d345e25808))
* **runs:** offer Continue on resumable failed runs (cli_exited, rate limit past its reset) ([#620](https://github.com/spacingmind/smind/issues/620)) ([f533981](https://github.com/spacingmind/smind/commit/f533981e135b884da7c54178c5d98899ccbd8084))
* **runs:** onRateLimit=fallback continues the work on the fallback profile (ADR-0041 F3) ([#557](https://github.com/spacingmind/smind/issues/557)) ([617a72e](https://github.com/spacingmind/smind/commit/617a72eb35ec547a9af028b86a2326e53fa7f48e))
* **runs:** parent notifier — a Lead is woken when a child's subtree is done (ADR-0041 N2) ([#552](https://github.com/spacingmind/smind/issues/552)) ([53bb181](https://github.com/spacingmind/smind/commit/53bb1810817c7013e4ba09ae974fbd2d863f5f22))
* **runs:** profile failover policy data and onRateLimit=wait (ADR-0041 F2) ([#555](https://github.com/spacingmind/smind/issues/555)) ([f200bda](https://github.com/spacingmind/smind/commit/f200bda1a820aeb9afcd5744ebecd4cdead2d680))
* **runs:** provider cooldown after a classified rate limit (ADR-0041 F1) ([#549](https://github.com/spacingmind/smind/issues/549)) ([1fa2445](https://github.com/spacingmind/smind/commit/1fa24451d1a6d71db3ab382510a388b362aa6bcb))
* **runs:** reply chat on child runs, notifyOnFinish, and held queue items (ADR-0041 N1) ([#551](https://github.com/spacingmind/smind/issues/551)) ([b9e3e3d](https://github.com/spacingmind/smind/commit/b9e3e3de19022149f42cfe33fb3bbe739eb06691))
* **runs:** typed rate_limited failure reason with resetAt (ADR-0041 R1) ([#541](https://github.com/spacingmind/smind/issues/541)) ([34a13ec](https://github.com/spacingmind/smind/commit/34a13ece1695e18191576123eb328a734c7ab756))
* set a provider's default model in Settings, and Ready (CLI login) on the Providers page (U15, U29) ([#563](https://github.com/spacingmind/smind/issues/563)) ([0e75d91](https://github.com/spacingmind/smind/commit/0e75d911f56b8842fc9fe163f247fab8c5596d40))
* **skills:** add single-agent-loop skill + step-0 audit of the in-smind orchestration ([#616](https://github.com/spacingmind/smind/issues/616)) ([1250ec1](https://github.com/spacingmind/smind/commit/1250ec17a3b0bfec54ccb46d5bfd245e17eba462))
* stalled-tree alert (ADR-0041 M2) ([#605](https://github.com/spacingmind/smind/issues/605)) ([a11c415](https://github.com/spacingmind/smind/commit/a11c415f7c4e2a13c99ff3e7516c3a7ca991faa0))
* sticky seats — a follow-up that omits the profile inherits the chat's last profile (ADR-0041) ([#571](https://github.com/spacingmind/smind/issues/571)) ([1a51841](https://github.com/spacingmind/smind/commit/1a51841b431b8847cf51273b08df231519b90197))
* **taskrunner:** claude-native asks before always-ask git/gh operations via --settings permissions.ask (G13) ([#596](https://github.com/spacingmind/smind/issues/596)) ([1390aef](https://github.com/spacingmind/smind/commit/1390aef2e6b04efc651e009179c2d70655be1f96))
* **taskrunner:** stream claude-native text and thinking, keep the partial answer on Stop ([#528](https://github.com/spacingmind/smind/issues/528)) ([f2226d1](https://github.com/spacingmind/smind/commit/f2226d1272c4d5724ee3ebdea8f00c9e4f729c66))
* the seat contract on agent profiles — data, validation, CLI, MCP (ADR-0041 S1) ([#561](https://github.com/spacingmind/smind/issues/561)) ([a1cfd46](https://github.com/spacingmind/smind/commit/a1cfd468b79d3da93a251b1d0e400a91f07be18a))
* the seat role pack, `smind profile seed roles`, `task send --profile` (ADR-0041 S4a) ([#566](https://github.com/spacingmind/smind/issues/566)) ([c0aafc8](https://github.com/spacingmind/smind/commit/c0aafc845d32337ac3e8aee5edd37d34f1e51fa3))
* **ui:** @ file mention, PR/issue picker and Attach menu (ADR-0038 6b/6c) ([#476](https://github.com/spacingmind/smind/issues/476)) ([54b79b8](https://github.com/spacingmind/smind/commit/54b79b8e5e6ef12710628574d0c3d5598363c5ca))
* **ui:** a rate-limited run in the web footer, sidebar, lineage and mobile (ADR-0041 R3) ([#550](https://github.com/spacingmind/smind/issues/550)) ([a23b264](https://github.com/spacingmind/smind/commit/a23b264f7603eb5783d699b3c60edb7c8e89d2b5))
* **ui:** Add to chat for changed files, hunks and Files rows (ADR-0038 G10) ([#498](https://github.com/spacingmind/smind/issues/498)) ([235d22e](https://github.com/spacingmind/smind/commit/235d22e9f52d929bd634928200225f6b018a36fa))
* **ui:** archive risk dialog, Archived view and Restore (ADR-0039 G8 web) ([#545](https://github.com/spacingmind/smind/issues/545)) ([7196e8a](https://github.com/spacingmind/smind/commit/7196e8a55129d3f5ed5e9f6d81a630b31168d2f4))
* **ui:** New Task Start-from branch/PR/issue and the fork-PR setup gate (ADR-0039 G4) ([#537](https://github.com/spacingmind/smind/issues/537)) ([ad36404](https://github.com/spacingmind/smind/commit/ad36404746b325d5a4251df3a6d425fe41dc149c))
* **ui:** previewed Create PR, Update PR and the no-origin blocker (ADR-0039 G3) ([#538](https://github.com/spacingmind/smind/issues/538)) ([60904c1](https://github.com/spacingmind/smind/commit/60904c1d0af9c625722268b6851a185f4d3ffd5f))
* **ui:** Settings → GitHub card with token paste (ADR-0039 G12 web) ([#548](https://github.com/spacingmind/smind/issues/548)) ([5d5cb78](https://github.com/spacingmind/smind/commit/5d5cb78233c5f82f5ab02083dae8dcba56a9e413))
* **ui:** task git and PR state in the sidebar, header and composer; remove task.stats (ADR-0039) ([#497](https://github.com/spacingmind/smind/issues/497)) ([0a2ee25](https://github.com/spacingmind/smind/commit/0a2ee252f57df17fbf579df84b0306e53995ff51))
* **web,mobile:** Retry on fallback, Wait until, and continued-on badge for a rate-limited run (ADR-0041 AC17/AC20) ([#580](https://github.com/spacingmind/smind/issues/580)) ([1bbed51](https://github.com/spacingmind/smind/commit/1bbed51dc850bb3623a1e65083bb934b7cdb96b7))
* **web:** composer chip resolves an unresolved Default model from the last run ([#579](https://github.com/spacingmind/smind/issues/579)) ([77a30d2](https://github.com/spacingmind/smind/commit/77a30d209a0b5d39264a50a42ee0b0dfffb4555b))
* **web:** Draft with agent button in the commit bar (G17) ([#606](https://github.com/spacingmind/smind/issues/606)) ([7e2e233](https://github.com/spacingmind/smind/commit/7e2e233d61e351cdbda339e5273db773ca9694a6))
* **web:** drop per-chat cost display; subscription label + Space group-by in Usage ([#608](https://github.com/spacingmind/smind/issues/608)) ([6b6836b](https://github.com/spacingmind/smind/commit/6b6836b44342434548a922270f5e484d36d3935d))
* **web:** PR panel tab with checks, reviews, threads and send to chat (G9 web) ([#593](https://github.com/spacingmind/smind/issues/593)) ([225c8e1](https://github.com/spacingmind/smind/commit/225c8e171852585c7377f127288aeae3fc2a851e))
* **web:** provider ids as strings, Settings instances and one-click Add instance (ADR-0042 P0.2, AC37) ([#628](https://github.com/spacingmind/smind/issues/628)) ([182b6c6](https://github.com/spacingmind/smind/commit/182b6c653670433ce167134e8f0b211314471371))
* **web:** Push and Update from base card and menu (G7 web) ([#583](https://github.com/spacingmind/smind/issues/583)) ([748daf8](https://github.com/spacingmind/smind/commit/748daf8cbade196d97fbd05c086f51a1aaa01f06))
* **web:** seat-contract and failover fields in the agent editor (ADR-0041 S1w) ([#576](https://github.com/spacingmind/smind/issues/576)) ([1e717cb](https://github.com/spacingmind/smind/commit/1e717cb3f42a8b24282d4ad855d75161a24c8a9a))
* **web:** Settings → Plugins page and from-plugin owner badges (ADR-0042 PA.4) ([#635](https://github.com/spacingmind/smind/issues/635)) ([d56cc83](https://github.com/spacingmind/smind/commit/d56cc83bd86c16ce31ea6f434581c478767de40e))
* **web:** sidebar stage view (Working / Ready to review / Done) ([#597](https://github.com/spacingmind/smind/issues/597)) ([311ad6a](https://github.com/spacingmind/smind/commit/311ad6a63f01c0a41c09ffb78d5b57a1f2fd5bef))
* **web:** the composer sends profileId when an applied agent profile is unchanged (ADR-0041 S2w) ([#568](https://github.com/spacingmind/smind/issues/568)) ([d12c21a](https://github.com/spacingmind/smind/commit/d12c21a30514150624d0c5d3d27f945f5540fbab))
* **web:** tree budget chip and popover in the root task header (ADR-0041 A5) ([#604](https://github.com/spacingmind/smind/issues/604)) ([b49b04d](https://github.com/spacingmind/smind/commit/b49b04da21f9e420806c110342a4e9fbae4f3619))
* **workspace:** archive risk preview, merged-branch cleanup and Restore (ADR-0039 G8 daemon) ([#544](https://github.com/spacingmind/smind/issues/544)) ([0079063](https://github.com/spacingmind/smind/commit/0079063395d5ec139aec99ccbf569b510679801e))
* **workspace:** stored task base, default base branch, no reflog/develop constant (ADR-0039 G1) ([#469](https://github.com/spacingmind/smind/issues/469)) ([bbea7b0](https://github.com/spacingmind/smind/commit/bbea7b0576db3f8f743a6ad9b5a3de0ef9257430))
* **wsapi:** admission policy for identified seat callers (ADR-0041 S3) ([#567](https://github.com/spacingmind/smind/issues/567)) ([a60a201](https://github.com/spacingmind/smind/commit/a60a2012faa72e1f0950f430765133f468a56f61))
* **wsapi:** forge status and GitHub token login over a secure channel (ADR-0039 G12 daemon) ([#547](https://github.com/spacingmind/smind/issues/547)) ([1e3a56f](https://github.com/spacingmind/smind/commit/1e3a56fce18df856596413d7d01f61122c5409aa))
* **wsapi:** run.start takes a human-only notBefore (holds the prompt in the queue) ([#573](https://github.com/spacingmind/smind/issues/573)) ([55e9106](https://github.com/spacingmind/smind/commit/55e910656cb85c969630379dd8e496f4d05f65da))
* **wsapi:** task.prDetails, task.prDetailsFocus, task.prCheckLog (G9 daemon) ([#588](https://github.com/spacingmind/smind/issues/588)) ([76148c8](https://github.com/spacingmind/smind/commit/76148c894276500aa56cdc149b8706b96c0d43d8))
* **wsapi:** task.push and task.updateFromBase (G7 daemon) ([#582](https://github.com/spacingmind/smind/issues/582)) ([192af31](https://github.com/spacingmind/smind/commit/192af3145e68aaa912de95baf529974b9f5b5611))


### Bug Fixes

* **attach:** full decode for png/jpeg/gif bodies within a pixel budget; cleanup tests for space/workspace delete ([#474](https://github.com/spacingmind/smind/issues/474)) ([42e3c86](https://github.com/spacingmind/smind/commit/42e3c86a69f2ec0b74043de1aab79fa8782475e9))
* **cli:** drop runSummaryRow fields declared twice after [#506](https://github.com/spacingmind/smind/issues/506) and [#507](https://github.com/spacingmind/smind/issues/507) ([#513](https://github.com/spacingmind/smind/issues/513)) ([e9583ec](https://github.com/spacingmind/smind/commit/e9583ec585cba539b0e1976b728372e17b2fe9c1))
* **cli:** stop concurrent task wait tests racing on os.Stdout/os.Stderr ([#626](https://github.com/spacingmind/smind/issues/626)) ([f5ae697](https://github.com/spacingmind/smind/commit/f5ae697d23be8f61b91c9be38732aa02745cbecd))
* **desktop:** an unavailable global shortcut no longer stops the app starting ([#591](https://github.com/spacingmind/smind/issues/591)) ([0f0b91b](https://github.com/spacingmind/smind/commit/0f0b91bbafd36423816acfb96d9928ece3b7f032))
* **desktop:** keep the proxy port across launches so UI preferences persist ([#590](https://github.com/spacingmind/smind/issues/590)) ([75db627](https://github.com/spacingmind/smind/commit/75db627b5eb553ce855e71fb812a778d64480250))
* **desktop:** log at info in release builds, never the WS frames or token ([#589](https://github.com/spacingmind/smind/issues/589)) ([d53797f](https://github.com/spacingmind/smind/commit/d53797f1f4234937f974fa835a72e0e971058327))
* **desktop:** Restart/Update wait for the old daemon to exit; reap the daemon child ([#601](https://github.com/spacingmind/smind/issues/601)) ([c3fa1ee](https://github.com/spacingmind/smind/commit/c3fa1eeeaa63d0029b02aab32f2da0f729357546))
* **desktop:** start the managed daemon with the user's login-shell PATH ([#484](https://github.com/spacingmind/smind/issues/484)) ([dcdcd30](https://github.com/spacingmind/smind/commit/dcdcd300612f102a3ccde28cbf590e0304dbe762))
* **install:** --desktop refuses only when the app being replaced is running ([#592](https://github.com/spacingmind/smind/issues/592)) ([0c8aa21](https://github.com/spacingmind/smind/commit/0c8aa2112ed654f729dc16ec5580e31b3b847b3d))
* **mobile:** every run attach shows the run's own prompt ([#501](https://github.com/spacingmind/smind/issues/501)) ([9473336](https://github.com/spacingmind/smind/commit/94733360ab504a62bbfca6961cb0646243042089))
* **mobile:** first-prompt bubble on a live run, expo-dev-client, SDK 58 patch drift ([#490](https://github.com/spacingmind/smind/issues/490)) ([b0999d9](https://github.com/spacingmind/smind/commit/b0999d9c10bfcce24cc526482984a7038402e284))
* **runs:** a claude-native launch always passes an explicit --model, or is refused (ADR-0025) ([#633](https://github.com/spacingmind/smind/issues/633)) ([40d4919](https://github.com/spacingmind/smind/commit/40d49195dee441a872ce504f2ddbcd53fef2bac2))
* **runs:** a failed run's error leads with the agent's own cause ([#505](https://github.com/spacingmind/smind/issues/505)) ([88eda2a](https://github.com/spacingmind/smind/commit/88eda2aee8beb2cb2afcc5678a4ab9679ff2feef))
* **runs:** a GLM rate-limit reset time is Asia/Shanghai (UTC+8) wall time, not the daemon's zone ([#553](https://github.com/spacingmind/smind/issues/553)) ([629a84e](https://github.com/spacingmind/smind/commit/629a84e0d294d9649a4785667a7c7f4e857df06b))
* **runs:** a run cut off by a daemon restart says so and can be continued ([#529](https://github.com/spacingmind/smind/issues/529)) ([d7a6de5](https://github.com/spacingmind/smind/commit/d7a6de587f1fe9d35e965d6adedb613f7fc762b9))
* **runs:** a run woken by a child event keeps its parent chat's profile ([#569](https://github.com/spacingmind/smind/issues/569)) ([64b520a](https://github.com/spacingmind/smind/commit/64b520a1a89d7f33b486f86a9d470fedff8949d8))
* **runs:** Claude Code's 'You've hit your session limit' refusal is a rate-limited error, not a done run ([#575](https://github.com/spacingmind/smind/issues/575)) ([f445bb3](https://github.com/spacingmind/smind/commit/f445bb38bef6d704c8c643a4fb2c6d26610e937c))
* **runs:** drain the claude CLI's stderr before building the cli_exited error ([#637](https://github.com/spacingmind/smind/issues/637)) ([45ed031](https://github.com/spacingmind/smind/commit/45ed031e438982967e257510d48ab4922f6add50))
* **runs:** persist how a permission was resolved ([#522](https://github.com/spacingmind/smind/issues/522)) ([69e8aff](https://github.com/spacingmind/smind/commit/69e8affab970dc86cc221f47b8bc51ebbeac4522))
* **runs:** say a failed run's cause once ([#525](https://github.com/spacingmind/smind/issues/525)) ([492847f](https://github.com/spacingmind/smind/commit/492847f6166321b252ed66c4efecd9b9555871fe))
* **runs:** the chat/provider binding error names the fix ([#510](https://github.com/spacingmind/smind/issues/510)) ([9f50d43](https://github.com/spacingmind/smind/commit/9f50d439b36717ad6fc754c5706bc3901740d58c))
* **runs:** type a claude CLI exit without a result as cli_exited, keep its partial usage ([#619](https://github.com/spacingmind/smind/issues/619)) ([3e53851](https://github.com/spacingmind/smind/commit/3e53851f5a769b1197d48f6af420247a34d836f5))
* show the reconnect state at once and freeze live affordances while disconnected (U14) ([#560](https://github.com/spacingmind/smind/issues/560)) ([53b916e](https://github.com/spacingmind/smind/commit/53b916e13192139797fc8fb730a036ba2f86188c))
* **sync:** G7 follow-ups (sentences, rebase reason, sync latch, PR-head push) ([#585](https://github.com/spacingmind/smind/issues/585)) ([2871c31](https://github.com/spacingmind/smind/commit/2871c31eb8e905ca88c43553d5628411c6e26793))
* **taskrunner:** a resumed claude-native run no longer ends at a stale background-task result ([#523](https://github.com/spacingmind/smind/issues/523)) ([b5b628e](https://github.com/spacingmind/smind/commit/b5b628eae76864adae34a2382bd90c6a7816bace))
* **taskrunner:** claude-native permission prompts reach the daemon ([#502](https://github.com/spacingmind/smind/issues/502)) ([e63f2a2](https://github.com/spacingmind/smind/commit/e63f2a2378688f98aaf47c099080c80ae14c2aab))
* **taskrunner:** claude-native reports each turn's own usage, not the session's running total ([#540](https://github.com/spacingmind/smind/issues/540)) ([5c2749b](https://github.com/spacingmind/smind/commit/5c2749bcb973b6620591467e36d47f45441c0044))
* **test:** keep the probe provider-env test off Windows ([#607](https://github.com/spacingmind/smind/issues/607)) ([6fe6064](https://github.com/spacingmind/smind/commit/6fe6064ff851ae63eef093dbcc3de3926ccaab78))
* **ui:** a denied permission no longer reads 'You approved' ([#518](https://github.com/spacingmind/smind/issues/518)) ([d8a6eb5](https://github.com/spacingmind/smind/commit/d8a6eb5c9e62cd3abaf59a55787d7cd5981acbf4))
* **ui:** a new terminal takes keyboard focus and uses the UI monospace font ([#526](https://github.com/spacingmind/smind/issues/526)) ([71ffa69](https://github.com/spacingmind/smind/commit/71ffa69e880029d8599d60218eb5bf2a1d39f000))
* **ui:** a run blocked on a permission says it is waiting for the user ([#519](https://github.com/spacingmind/smind/issues/519)) ([d40dda7](https://github.com/spacingmind/smind/commit/d40dda76a301133cfafc647f1544324d1907f2c2))
* **ui:** keep a followed chat pinned to its tail when content grows ([#514](https://github.com/spacingmind/smind/issues/514)) ([f44c440](https://github.com/spacingmind/smind/commit/f44c440e226cb0eafd46f946266952c4bf65ea6d))
* **ui:** one header per file in the by-file diff; no commit bar in whole-diff mode (dogfood U4, U5) ([#533](https://github.com/spacingmind/smind/issues/533)) ([e341c55](https://github.com/spacingmind/smind/commit/e341c55d2e35dfa60cfbf33bb54fd87a2382753c))
* **ui:** picking a task in the compact sidebar sheet closes it ([#511](https://github.com/spacingmind/smind/issues/511)) ([149cc16](https://github.com/spacingmind/smind/commit/149cc164d7094451c045fcdecdb6febb8840190a))
* **ui:** provider health asks whether a run can start, not whether an account exists ([#536](https://github.com/spacingmind/smind/issues/536)) ([b26dfe3](https://github.com/spacingmind/smind/commit/b26dfe3f5538472f3120e50c17af089477eac49d))
* **ui:** review comments sit under the line they are about ([#534](https://github.com/spacingmind/smind/issues/534)) ([4518e47](https://github.com/spacingmind/smind/commit/4518e472f8878068392ff6bf6a65e0c2feb53947))
* **ui:** submitting a review confirms it and shows the chat that received it ([#535](https://github.com/spacingmind/smind/issues/535)) ([c5bc30b](https://github.com/spacingmind/smind/commit/c5bc30b314aaa0d66c794ae0ad8523dd53f87c1c))
* **ui:** terminal header title, hover-card status, one-row usage chips (U23, U28, U30) ([#562](https://github.com/spacingmind/smind/issues/562)) ([e43fd65](https://github.com/spacingmind/smind/commit/e43fd65e7b693f0d916c03db1da188b60d00b406))
* **ui:** the Attach menu hands off to the picker and mention list with no gap ([#491](https://github.com/spacingmind/smind/issues/491)) ([8a788bf](https://github.com/spacingmind/smind/commit/8a788bfa193e7bc77aa1095f2644583d8be78f63))
* **ui:** the composer chip says Waiting for you while a permission is unanswered (U26) ([#542](https://github.com/spacingmind/smind/issues/542)) ([ca473ce](https://github.com/spacingmind/smind/commit/ca473ce70f39a143962885bfd311dc098d03a504))
* **ui:** the diff defaults to unified on a phone-width window ([#527](https://github.com/spacingmind/smind/issues/527)) ([18bac01](https://github.com/spacingmind/smind/commit/18bac01817b6781fb5e9a787df8b525d05032b51))
* **ui:** the lightbox close button is visible on any image; a subtler drop cue (dogfood U8, U27) ([#532](https://github.com/spacingmind/smind/issues/532)) ([1f04bcc](https://github.com/spacingmind/smind/commit/1f04bccd4e53d7e27d8a0c998d8900c1d2e963d4))
* **ui:** workspace/space row menus close without an exit animation when an item opens a dialog ([#475](https://github.com/spacingmind/smind/issues/475)) ([164594a](https://github.com/spacingmind/smind/commit/164594a126cb7c42a0970dc5e55f9bac94306f4e))
* **web:** built-in GLM and Kimi keep the agent glyph; generic icon only for unknown providers ([#629](https://github.com/spacingmind/smind/issues/629)) ([5ed6bc2](https://github.com/spacingmind/smind/commit/5ed6bc259ddf682cd8a155b3749d55a644edd2a0))
* **web:** evidence-pass follow-ups: narrow header, quiet PR refresh, vanished PR, probe table/estimate, picker, dialog ([#614](https://github.com/spacingmind/smind/issues/614)) ([18feb7f](https://github.com/spacingmind/smind/commit/18feb7f155baadeae9e8700c61ed594c4a54fe4b))
* **web:** G18 stacked-task UX polish (base switch, PR base, hover, mobile, provider readiness) ([#611](https://github.com/spacingmind/smind/issues/611)) ([458541c](https://github.com/spacingmind/smind/commit/458541c2ea867814731f5e71a0ca607ab73718f0))
* **web:** Push card Remote row shows the real push target (origin.pushTarget) ([#587](https://github.com/spacingmind/smind/issues/587)) ([31db15c](https://github.com/spacingmind/smind/commit/31db15ce2e9e45313523604ef593f87473113044))
* **web:** screenshot evidence pass for attachments, probe card, task tiers (+3 390px/flash fixes) ([#613](https://github.com/spacingmind/smind/issues/613)) ([0702d8c](https://github.com/spacingmind/smind/commit/0702d8c6ec426a7bccc39889daa2d35219a546e6))
* **web:** screenshot evidence pass for pr-panel, tree-budget, profile editor (+2 fade-out fixes) ([#612](https://github.com/spacingmind/smind/issues/612)) ([770fcce](https://github.com/spacingmind/smind/commit/770fcce05742c0a0ec46f069444c799573b31272))
* **workspace:** cap task slug length at 40 ([#492](https://github.com/spacingmind/smind/issues/492)) ([e57a64e](https://github.com/spacingmind/smind/commit/e57a64ec516359719177f920deb5590684d5f277))

## [0.14.0](https://github.com/spacingmind/smind/compare/v0.13.1...v0.14.0) (2026-10-22)


### Features

* **attach:** prompt attachments on the daemon (ADR-0038 PR 2) ([#463](https://github.com/spacingmind/smind/issues/463)) ([8cb01c1](https://github.com/spacingmind/smind/commit/8cb01c1cdb9d7589951dc925dfaed34e9bdd92fe))
* **forge:** gh client and forge.search RPC (ADR-0038 §4) ([#459](https://github.com/spacingmind/smind/issues/459)) ([c023a15](https://github.com/spacingmind/smind/commit/c023a15496e575300b008cc27dcc20641899abc9))
* **learning:** one-shot reflector retry with gate findings (ADR-0037 D11) ([#442](https://github.com/spacingmind/smind/issues/442)) ([06e9e84](https://github.com/spacingmind/smind/commit/06e9e84b75a67be0efbf98bec69dd399a3bcd624))
* **learning:** prevalence scan for pending proposals (ADR-0037 stage 0) ([#441](https://github.com/spacingmind/smind/issues/441)) ([4aa4282](https://github.com/spacingmind/smind/commit/4aa4282d70128f3b3fc07c606b3f48658278c9df))
* **learning:** probe arm, sandbox and attested projection (ADR-0037 4a) ([#450](https://github.com/spacingmind/smind/issues/450)) ([f9ade77](https://github.com/spacingmind/smind/commit/f9ade77f4769804e7459a95573919979e194346a))
* **learning:** probe service, wire API and CLI (ADR-0037 4b) ([#451](https://github.com/spacingmind/smind/issues/451)) ([#452](https://github.com/spacingmind/smind/issues/452)) ([2735e52](https://github.com/spacingmind/smind/commit/2735e52d5f43348e3e1bdea7260ef1a6bd56f751))
* **mobile:** composer, queue strip and Stop/Send in the reference desktop workbench look (M5) ([#460](https://github.com/spacingmind/smind/issues/460)) ([2dc4f11](https://github.com/spacingmind/smind/commit/2dc4f11daec567d237d336deefb846eb3a038aaf))
* **mobile:** Expo Router native stack (ADR-0036) ([#436](https://github.com/spacingmind/smind/issues/436)) ([a36d543](https://github.com/spacingmind/smind/commit/a36d543210ecfc3dca55c559221efd8f4ccafb25))
* **mobile:** foundations — Zai tokens, UiHost tint, UI primitives, icon registry, modular smoke ([#449](https://github.com/spacingmind/smind/issues/449)) ([a865784](https://github.com/spacingmind/smind/commit/a865784f380076a43367f933f4ca3e0032cba6d3))
* **mobile:** pairing, status cards and password prompt in the reference desktop workbench look (M2) ([#454](https://github.com/spacingmind/smind/issues/454)) ([f0b157f](https://github.com/spacingmind/smind/commit/f0b157f19a5df820cbef73fed4cec1475b8b2bdc))
* **mobile:** task list in the reference desktop workbench look with a connection sheet (M3) ([#455](https://github.com/spacingmind/smind/issues/455)) ([1c0edd0](https://github.com/spacingmind/smind/commit/1c0edd08096dffb51f1861608325b3b231170a80))
* **mobile:** task transcript in the reference desktop workbench look (M4) ([#453](https://github.com/spacingmind/smind/issues/453)) ([0ca95de](https://github.com/spacingmind/smind/commit/0ca95de2bb77dd755974694a5b8954cd11bba4aa))
* **ui:** learning probe card (ADR-0037 4c) ([#448](https://github.com/spacingmind/smind/issues/448)) ([c0efd7e](https://github.com/spacingmind/smind/commit/c0efd7e3aed7921fab09870bcecadeb0d910bb12))
* **ui:** prompt attachments in the composer and timeline (ADR-0038 6a) ([#465](https://github.com/spacingmind/smind/issues/465)) ([15ebcd0](https://github.com/spacingmind/smind/commit/15ebcd06ca2b6915230d20a62a17612a8dea0569))


### Bug Fixes

* **desktop:** clippy --all-targets -D warnings passes; run it in desktop-check ([#470](https://github.com/spacingmind/smind/issues/470)) ([dac1a67](https://github.com/spacingmind/smind/commit/dac1a671329d1e5eb469e34e9e8f743175d0e9b5))
* **desktop:** let the webview receive dropped files ([#468](https://github.com/spacingmind/smind/issues/468)) ([03019ec](https://github.com/spacingmind/smind/commit/03019eceb0529a8ad4680c517b8ed1e2a4af4b61))
* **learning:** announce a job as queued before its goroutine can announce running ([#447](https://github.com/spacingmind/smind/issues/447)) ([121edd0](https://github.com/spacingmind/smind/commit/121edd066da1ad99956b19b51e8f1cf8fff4d523))
* **learning:** probe failed by restart explains itself; one dollar format on the probe card ([#456](https://github.com/spacingmind/smind/issues/456)) ([faf155e](https://github.com/spacingmind/smind/commit/faf155e7af60967d18bb8c89c17e8bf2fa1d4b0a))
* **ui:** diff pane quality — gutters, dark syntax, narrow header, errors, review routing ([#462](https://github.com/spacingmind/smind/issues/462)) ([5b90afa](https://github.com/spacingmind/smind/commit/5b90afae47769b54a0016783a02721bd242dcb5e))

## [0.13.1](https://github.com/spacingmind/smind/compare/v0.13.0...v0.13.1) (2026-10-20)


### Bug Fixes

* **docker:** pin the relay fingerprint in the image's relay-connect test ([#443](https://github.com/spacingmind/smind/issues/443)) ([9fe47e2](https://github.com/spacingmind/smind/commit/9fe47e2ca06af8ffbfbf70c25142db39abb74b65))

## [0.13.0](https://github.com/spacingmind/smind/compare/v0.12.0...v0.13.0) (2026-10-20)


### ⚠ BREAKING CHANGES

* **mobile:** E2EE v2 in the TypeScript relay client (ADR-0035) ([#434](https://github.com/spacingmind/smind/issues/434))
* **desktop:** E2EE v2 in the Rust relay client (ADR-0035) ([#433](https://github.com/spacingmind/smind/issues/433))
* **relay:** E2EE v1 is removed; v1 and v2 peers refuse each other.

### Features

* **accounts:** loginId and account.oauthComplete paste-the-redirect (ADR-0033 B2) ([#389](https://github.com/spacingmind/smind/issues/389)) ([011a8ec](https://github.com/spacingmind/smind/commit/011a8ecefb93d5bbe4c064f24302dd3e97c75826))
* **accounts:** OpenAI device-code login, listener hardening and paste-only fallback (ADR-0033 B3) ([#396](https://github.com/spacingmind/smind/issues/396)) ([a0cba25](https://github.com/spacingmind/smind/commit/a0cba254b1dd6364b46de54c037cd67118d8b6ec))
* **accounts:** stable account identity and in-place re-login (ADR-0033 B1) ([#385](https://github.com/spacingmind/smind/issues/385)) ([cace011](https://github.com/spacingmind/smind/commit/cace0114fbbac89bd96d5f7c38bbef2d9cedd860))
* **cli:** smind service for systemd and launchd (ADR-0031 P8) ([#348](https://github.com/spacingmind/smind/issues/348)) ([0714031](https://github.com/spacingmind/smind/commit/07140310cc635aa516b5649e47669aebb7cd023a))
* **cli:** smind service for Windows via a per-user scheduled task (ADR-0031 P9) ([#353](https://github.com/spacingmind/smind/issues/353)) ([f82dceb](https://github.com/spacingmind/smind/commit/f82dceb6faddddf866c22ca5b1e44627ed6a435c))
* **cli:** smind task mode for humans (D12) ([#369](https://github.com/spacingmind/smind/issues/369)) ([96aa2ae](https://github.com/spacingmind/smind/commit/96aa2ae872d332d32186b97b6ebe2cf919fcb0ee))
* daemon.info and an older-daemon notice (ADR-0031 P10) ([#356](https://github.com/spacingmind/smind/issues/356)) ([a2a73b5](https://github.com/spacingmind/smind/commit/a2a73b5d13434ae665b5e1b3f1175deee2a69764))
* **desktop:** connect to relays with a CA-issued certificate (ADR-0031 P12c follow-up) ([#363](https://github.com/spacingmind/smind/issues/363)) ([3a0d6f5](https://github.com/spacingmind/smind/commit/3a0d6f5cb990729df52cd14d6b5f6540e35078d4))
* **desktop:** E2EE v2 in the Rust relay client (ADR-0035) ([#433](https://github.com/spacingmind/smind/issues/433)) ([8437454](https://github.com/spacingmind/smind/commit/8437454bd2f6c0c1f58981a7e520ae9b35bf65d8))
* **desktop:** first-run and connection onboarding (ADR-0031 P5) ([#357](https://github.com/spacingmind/smind/issues/357)) ([b517e53](https://github.com/spacingmind/smind/commit/b517e53d22988c5bc7f89fa6229fb3db7108f70a))
* **desktop:** relay device identity, keepalive and multi-device (ADR-0031 P13a) ([#351](https://github.com/spacingmind/smind/issues/351)) ([b59cc8a](https://github.com/spacingmind/smind/commit/b59cc8a3bc51bcadbae9683aecbce80a0795e2a1))
* direct connections with a daemon password and smind config (ADR-0031 P4) ([#349](https://github.com/spacingmind/smind/issues/349)) ([9bc05fb](https://github.com/spacingmind/smind/commit/9bc05fbe4e918533436fcc93dd10cff89c755dc8))
* Docker image for homelab daemons (ADR-0031 P11) ([#358](https://github.com/spacingmind/smind/issues/358)) ([769c18a](https://github.com/spacingmind/smind/commit/769c18ae3a9ac6709ce5cddcf75bb454d2b85be4))
* **learning:** approval service and landing re-check (ADR-0026 B4a) ([#405](https://github.com/spacingmind/smind/issues/405)) ([9f1cf4e](https://github.com/spacingmind/smind/commit/9f1cf4e2e8b4674bdf7a5569d6b37420b5f38544))
* **learning:** collector, reflect job pipeline and daemon wiring (ADR-0026 B2d) ([#413](https://github.com/spacingmind/smind/issues/413)) ([8d1fc4b](https://github.com/spacingmind/smind/commit/8d1fc4b1cdf1d6344bf8dde1f2eb3ebf9aeb471d))
* **learning:** connect collector, delivery, wsapi; budget in status; export RPC and CLI (ADR-0026 B6) ([#418](https://github.com/spacingmind/smind/issues/418)) ([06a0500](https://github.com/spacingmind/smind/commit/06a050021593fc1563a838ac5c3b78494d51111c))
* **learning:** curator job and library snapshots (ADR-0026 B5b) ([#417](https://github.com/spacingmind/smind/issues/417)) ([2da418b](https://github.com/spacingmind/smind/commit/2da418baad2ed8a069dbffbfc9cabc9d80a110a0))
* **learning:** deterministic gate, similarity check, human-skill loader (ADR-0026 B1c) ([#394](https://github.com/spacingmind/smind/issues/394)) ([adbd009](https://github.com/spacingmind/smind/commit/adbd009d010cee1201223ef90e5c5f4405a2aac3))
* **learning:** explicit skill export with symlink-safe install (ADR-0026 B5a) ([#410](https://github.com/spacingmind/smind/issues/410)) ([88a590e](https://github.com/spacingmind/smind/commit/88a590e42fc44470273ac3196f6ae1b9080862e4))
* **learning:** learned-skill delivery, load counting and lifecycle application (ADR-0026 B3b) ([#414](https://github.com/spacingmind/smind/issues/414)) ([ddf7d8c](https://github.com/spacingmind/smind/commit/ddf7d8ca402de82ac314072d56439fdd4e8efc43))
* **learning:** read-only projection, ACP preface and load matcher (ADR-0026 B3a) ([#406](https://github.com/spacingmind/smind/issues/406)) ([4203507](https://github.com/spacingmind/smind/commit/42035074dcf726c9638ee95bc628fd5440192d1d))
* **learning:** redactor and learning config section (ADR-0026 B1b) ([#393](https://github.com/spacingmind/smind/issues/393)) ([162dbaf](https://github.com/spacingmind/smind/commit/162dbafc43439ab79661e4899c2ae99f1608520d))
* **learning:** reflector/curator prompts and strict output parser (ADR-0026 B2e) ([#403](https://github.com/spacingmind/smind/issues/403)) ([f2f544c](https://github.com/spacingmind/smind/commit/f2f544cddc1627f981ff5d4a9947b00061b8c8bc))
* **learning:** run origin persistence, isolated start option and executor (ADR-0026 B2f) ([#408](https://github.com/spacingmind/smind/issues/408)) ([e340314](https://github.com/spacingmind/smind/commit/e340314337c78efc29bea0779aa80f0866deb375))
* **learning:** run purpose, hidden system tasks, run-finished observer (ADR-0026 B2b) ([#401](https://github.com/spacingmind/smind/issues/401)) ([897920a](https://github.com/spacingmind/smind/commit/897920a9d1f086bca0ae2be95531d3666ab2a148))
* **learning:** store schema, ledger/versions, lifecycle function (ADR-0026 B1a) ([#392](https://github.com/spacingmind/smind/issues/392)) ([152c67c](https://github.com/spacingmind/smind/commit/152c67ca4e081480429d30111b6519c9fb9b93c3))
* **learning:** window builder and eligibility predicates (ADR-0026 B2a) ([#400](https://github.com/spacingmind/smind/issues/400)) ([90a6750](https://github.com/spacingmind/smind/commit/90a675060fb4e7a727aa6b5b940a8ebec9f54890))
* **learning:** wsapi RPCs, lifecycle events and smind learn CLI (ADR-0026 B4b) ([#411](https://github.com/spacingmind/smind/issues/411)) ([6809aed](https://github.com/spacingmind/smind/commit/6809aed82c004c5c345dc70001fe14337930bdec))
* **mobile:** E2EE v2 in the TypeScript relay client (ADR-0035) ([#434](https://github.com/spacingmind/smind/issues/434)) ([5f3f352](https://github.com/spacingmind/smind/commit/5f3f35208ac9e28bfba84f9c3c743a540c267149))
* **mobile:** prompt for the daemon password on relay connections (ADR-0031 P13c) ([#362](https://github.com/spacingmind/smind/issues/362)) ([9d83182](https://github.com/spacingmind/smind/commit/9d831827d7f835b7ff79944086703a2353284d87))
* **mobile:** relay device identity, keepalive and multi-device (ADR-0031 P13b) ([#350](https://github.com/spacingmind/smind/issues/350)) ([fa22f59](https://github.com/spacingmind/smind/commit/fa22f594613d375c234257e795b86cf9b18466d0))
* **mobile:** show the needs-continue state and a Continue action for capped runs (ADR-0027 D13) ([#379](https://github.com/spacingmind/smind/issues/379)) ([b8b26ca](https://github.com/spacingmind/smind/commit/b8b26caf044868932ba04e624cb9bb7fc395da95))
* **mobile:** stop a live run; show delivered queued prompts ([#387](https://github.com/spacingmind/smind/issues/387)) ([d4b3647](https://github.com/spacingmind/smind/commit/d4b364766cf0f14a780b2b6428df83682cfe0b7f))
* **mobile:** use the daemon prompt queue while a run is live ([#383](https://github.com/spacingmind/smind/issues/383)) ([46d71c8](https://github.com/spacingmind/smind/commit/46d71c83f069b3e9de57032d66cacb07b9479393))
* **palette:** open the daemon settings sections from the palette ([#375](https://github.com/spacingmind/smind/issues/375)) ([5c9ddce](https://github.com/spacingmind/smind/commit/5c9ddceda4f1cc9a4c842962cb93d8b1d5a4ca41))
* **relay:** CA-verified TLS for relay clients and no silent trust-on-first-use (ADR-0031 P12c) ([#361](https://github.com/spacingmind/smind/issues/361)) ([eecd40b](https://github.com/spacingmind/smind/commit/eecd40bc30619de6bc7321813a19d786859a9b51))
* **relay:** E2EE v2 Go core — fresh daemon ephemeral key (ADR-0035) ([#431](https://github.com/spacingmind/smind/issues/431)) ([87b7496](https://github.com/spacingmind/smind/commit/87b7496d09a5ba0a21d75124597c0c43f06773bd))
* **relay:** require the daemon password from relay devices (ADR-0031 P13c) ([#360](https://github.com/spacingmind/smind/issues/360)) ([660080a](https://github.com/spacingmind/smind/commit/660080adba6fa0a2e909b5e071112132d5d7dcfc))
* **runs:** derived needs-continue disposition (D13) ([#373](https://github.com/spacingmind/smind/issues/373)) ([ff5a182](https://github.com/spacingmind/smind/commit/ff5a18220000b64279472a3516c39c2688606c74))
* **runs:** record base/head sha and dirty state for each run (O1) ([#367](https://github.com/spacingmind/smind/issues/367)) ([b230b83](https://github.com/spacingmind/smind/commit/b230b8303e4ddabf6c70f15e987942cfa321826b))
* **store:** SQLite WAL mode with synchronous=NORMAL ([#424](https://github.com/spacingmind/smind/issues/424)) ([ff7e3fc](https://github.com/spacingmind/smind/commit/ff7e3fca311aa8181ff865e80da4b4056c567a37))
* **taskrunner:** isolated no-tools claude-native run (ADR-0026 B2c) ([#402](https://github.com/spacingmind/smind/issues/402)) ([db2ef6a](https://github.com/spacingmind/smind/commit/db2ef6acaa675661e059d54168f15ae9a4a6917a))
* **tasks:** archive finished descendants and stop a whole task tree (H11) ([#376](https://github.com/spacingmind/smind/issues/376)) ([bc37b09](https://github.com/spacingmind/smind/commit/bc37b09f982f4425872a315bab251e24b6b96353))
* **ui:** export a learned skill and show the learning budget (ADR-0026 B4d) ([#420](https://github.com/spacingmind/smind/issues/420)) ([12bd4a0](https://github.com/spacingmind/smind/commit/12bd4a016ed4aa179c02c61f295ef580c7ced518))
* **ui:** learned skills inbox, detail and settings with the possible-duplicate view (ADR-0026 B4c) ([#412](https://github.com/spacingmind/smind/issues/412)) ([b94d5dd](https://github.com/spacingmind/smind/commit/b94d5ddc91dee5f3020d2b98478c4e7ac8ab87d4))
* **ui:** provider catalog, profiles and health on the shared query cache (ADR-0032 S3) ([#407](https://github.com/spacingmind/smind/issues/407)) ([2a783d6](https://github.com/spacingmind/smind/commit/2a783d64f6bd3236cbff2b4430708757bc30e519))
* **ui:** shared run-config pickers and one describeProfile (ADR-0032 S4) ([#415](https://github.com/spacingmind/smind/issues/415)) ([e0ba6af](https://github.com/spacingmind/smind/commit/e0ba6afa5432bbcaf6fe50a5d88907c441c5c869))
* **ui:** shared status, error, confirm and empty/loading primitives (ADR-0032 S5) ([#422](https://github.com/spacingmind/smind/issues/422)) ([9a6cf4a](https://github.com/spacingmind/smind/commit/9a6cf4a923379b3eeced079c6195adb88168a024))
* **ui:** TanStack Query foundation; accounts and plan usage share one cache (ADR-0032) ([#386](https://github.com/spacingmind/smind/issues/386)) ([4822d30](https://github.com/spacingmind/smind/commit/4822d302df8a1ef97a569f32a4f640108271fd31))
* **ui:** zustand preference stores, one formatRelativeTime and a shared workspace tree (ADR-0032 S6) ([#425](https://github.com/spacingmind/smind/issues/425)) ([a97f373](https://github.com/spacingmind/smind/commit/a97f373b39236d716e5875fc717adf2d5832f20b))
* **web:** connect form with sign-in methods, device code and paste-the-redirect (ADR-0033 B4) ([#409](https://github.com/spacingmind/smind/issues/409)) ([215e6fb](https://github.com/spacingmind/smind/commit/215e6fb0215435d7dae5cf59e74c382cc1659ed1))
* **web:** Providers tab redesign — master/detail, health badges, connect and re-login (ADR-0033 A1) ([#416](https://github.com/spacingmind/smind/issues/416)) ([682d3eb](https://github.com/spacingmind/smind/commit/682d3ebc6fc6ae33956c7a3be3ead8f9effa1e24))


### Bug Fixes

* **accounts:** Anthropic identity includes the organization uuid (ADR-0033 D6) ([#404](https://github.com/spacingmind/smind/issues/404)) ([c0be48c](https://github.com/spacingmind/smind/commit/c0be48c21559f6e88c2582e04505dd386abe99af))
* **cli:** race-free stdBuffer in serve tests ([#364](https://github.com/spacingmind/smind/issues/364)) ([3d0d7c9](https://github.com/spacingmind/smind/commit/3d0d7c93f92fb764da1ea24c2622e59fd6815468))
* **desktop:** keep connections the app doesn't understand instead of resetting the file ([#382](https://github.com/spacingmind/smind/issues/382)) ([55198f4](https://github.com/spacingmind/smind/commit/55198f40574bf6a6cbffd2697f1d950122566e43))
* **desktop:** open provider login pages and external links in the system browser ([#370](https://github.com/spacingmind/smind/issues/370)) ([6da752f](https://github.com/spacingmind/smind/commit/6da752f0b591d0f7dc78e1f709d520ef6a875021))
* **desktop:** verify an SSH tunnel's local port belongs to our ssh ([#381](https://github.com/spacingmind/smind/issues/381)) ([9ad9838](https://github.com/spacingmind/smind/commit/9ad98385147d13221878b4a5ac3172a5fb66db7c))
* **learning:** isolated run accepts the CLI's built-in plugins at init ([#426](https://github.com/spacingmind/smind/issues/426)) ([12d9ebd](https://github.com/spacingmind/smind/commit/12d9ebdc9bb3aee63b091a04c326aafd3dd505ad))
* **learning:** pin the Haiku model id; meter failed runs and cache tokens ([#428](https://github.com/spacingmind/smind/issues/428)) ([e7ae521](https://github.com/spacingmind/smind/commit/e7ae5217a03d11d8ef3904c238e7a97b4cbc6a50))
* **mobile:** explicit CSPRNG for relay keys and nonces ([#437](https://github.com/spacingmind/smind/issues/437)) ([3e6d030](https://github.com/spacingmind/smind/commit/3e6d030d4589ddfe8af4e442d9710fe7e44aa103))
* **relay:** bind device_hello to a daemon challenge; answer unknown methods ([#354](https://github.com/spacingmind/smind/issues/354)) ([f25fafb](https://github.com/spacingmind/smind/commit/f25fafb1773ef35b4446ade0ee260a5ee061ef45))
* **relay:** pin the relay's leaf certificate, not any certificate in the chain ([#355](https://github.com/spacingmind/smind/issues/355)) ([41d1154](https://github.com/spacingmind/smind/commit/41d115498721d03e5e6fa154533e376df5918ec5))
* **runs:** tree guard concurrency flakes ([#423](https://github.com/spacingmind/smind/issues/423)) ([eee600f](https://github.com/spacingmind/smind/commit/eee600f0a7d1adf6309b1ab7d8c491a02f4fa306))
* **service:** per-user Windows task, query errors, launchd enabled state, crash output in daemon.log ([#391](https://github.com/spacingmind/smind/issues/391)) ([cb5154e](https://github.com/spacingmind/smind/commit/cb5154ee1e5027577c2b6e8749775a39f823ba19))
* **test:** relay hello-replay and real-shell terminal flakes ([#397](https://github.com/spacingmind/smind/issues/397)) ([c78aaa6](https://github.com/spacingmind/smind/commit/c78aaa6ad1a1d6dd680d8f063e5811c8d4a83976))
* **test:** remove the root causes of recurring CI flakes ([#388](https://github.com/spacingmind/smind/issues/388)) ([8d5336d](https://github.com/spacingmind/smind/commit/8d5336df3d766bd547f795ed01191e80ab9b7c02))
* **windows:** make the nightly full suite pass on windows-latest ([#366](https://github.com/spacingmind/smind/issues/366)) ([9a773e5](https://github.com/spacingmind/smind/commit/9a773e52502793a90314df1f79175c32d28c0325))

## [0.12.0](https://github.com/spacingmind/smind/compare/v0.11.1...v0.12.0) (2026-10-15)


### Features

* **cli:** smind update with checksum verification (ADR-0031 P6) ([#341](https://github.com/spacingmind/smind/issues/341)) ([e25846c](https://github.com/spacingmind/smind/commit/e25846cf4c96be1dfa4a0997044743d6b3951840))
* **desktop:** add a connection from a relay pairing link (ADR-0031 P3) ([#342](https://github.com/spacingmind/smind/issues/342)) ([65906e5](https://github.com/spacingmind/smind/commit/65906e50fcf91949d2b1aa9f88e4008d11f604cd))
* **desktop:** bundle the native daemon in the Windows app, like macOS ([#334](https://github.com/spacingmind/smind/issues/334)) ([94c43b4](https://github.com/spacingmind/smind/commit/94c43b4a3c0209ccd3f7fbd7dc169126f95b7acb))
* install script fixes and install.ps1 for Windows (ADR-0031 P1) ([#339](https://github.com/spacingmind/smind/issues/339)) ([098299e](https://github.com/spacingmind/smind/commit/098299e16e4eacfc01cc24229b4c0647b8ffa89d))
* **relay:** "relay host" replaces the relay-side "workspace" wording (ADR-0031 P0) ([#338](https://github.com/spacingmind/smind/issues/338)) ([0e357b4](https://github.com/spacingmind/smind/commit/0e357b425a2d8e40782ef898b1627d04f9beeec2))
* **relay:** multi-device relay server, protocol additions and 3-device harness (ADR-0031 P12a) ([#345](https://github.com/spacingmind/smind/issues/345)) ([9a06ee4](https://github.com/spacingmind/smind/commit/9a06ee4ff39b7783c47aa4fa446701ce16f45c0f))
* **relay:** per-device sessions in the daemon bridge, device identity and smind relay devices (ADR-0031 P12b) ([#346](https://github.com/spacingmind/smind/issues/346)) ([b284c3c](https://github.com/spacingmind/smind/commit/b284c3c9b0d62e2944e4570149f0db01e6b311ae))
* **relay:** QR and PNG pairing offers + homelab quickstart (ADR-0031 P2) ([#340](https://github.com/spacingmind/smind/issues/340)) ([dadbedd](https://github.com/spacingmind/smind/commit/dadbedda6df1be6b1e0fa483342e801da6a9770b))
* **release:** sign checksums and verify them in smind update (ADR-0031 P7) ([#343](https://github.com/spacingmind/smind/issues/343)) ([d61c1a2](https://github.com/spacingmind/smind/commit/d61c1a234a305f3ae7021e21806b6ae2440a8b66))
* sMind as the product display name ([#336](https://github.com/spacingmind/smind/issues/336)) ([a9bcbf3](https://github.com/spacingmind/smind/commit/a9bcbf3d66b54c00e878738ead45eefa56592c9a))


### Bug Fixes

* **desktop:** relay pairings get a Windows-safe file name ([#344](https://github.com/spacingmind/smind/issues/344)) ([a0084ae](https://github.com/spacingmind/smind/commit/a0084aeb3970c1bab0de74b1282c7a3c2f6229b7))
* **desktop:** set the new relay Frame.keepalive field; build desktop on proto changes ([#347](https://github.com/spacingmind/smind/issues/347)) ([1d815cc](https://github.com/spacingmind/smind/commit/1d815cc59210b6626cb4cc23460b00b8238e3110))

## [0.11.1](https://github.com/spacingmind/smind/compare/v0.11.0...v0.11.1) (2026-10-13)


### Bug Fixes

* **desktop:** render update release notes as markdown ([#333](https://github.com/spacingmind/smind/issues/333)) ([9e76db5](https://github.com/spacingmind/smind/commit/9e76db53f10b96df56e91fe778e817c7e9068b86))
* **desktop:** traffic lights and caption buttons stay clear when the sidebar toggles ([#332](https://github.com/spacingmind/smind/issues/332)) ([f0cd6a2](https://github.com/spacingmind/smind/commit/f0cd6a217f849cb6ae58a2050143a14dba77583f))
* **web:** consistent icons via one registry ([#330](https://github.com/spacingmind/smind/issues/330)) ([e8f3064](https://github.com/spacingmind/smind/commit/e8f3064050719f6e52f2a319ca1a74ed18636801))

## [0.11.0](https://github.com/spacingmind/smind/compare/v0.10.0...v0.11.0) (2026-10-13)


### Features

* bundled orchestration skills + smind skill install|ls|uninstall ([#279](https://github.com/spacingmind/smind/issues/279)) ([90469fb](https://github.com/spacingmind/smind/commit/90469fbc3b1eb78280108cee6dd8fb67dbc833dd))
* default home dir is ~/.smind, with one-time migration from ~/.spacingmind ([#294](https://github.com/spacingmind/smind/issues/294)) ([9f71b49](https://github.com/spacingmind/smind/commit/9f71b49e618bbcbfc531ff8d47a3c06057d4a4e7))
* **desktop:** manage a native Windows daemon instead of WSL2 ([#311](https://github.com/spacingmind/smind/issues/311)) ([aaf0cd9](https://github.com/spacingmind/smind/commit/aaf0cd940e756439eda766f28b206bb72f3aaf44))
* **desktop:** signed auto-update via the Tauri 2 updater ([#274](https://github.com/spacingmind/smind/issues/274)) ([8b6ecf6](https://github.com/spacingmind/smind/commit/8b6ecf6c28cbf3adaab5463cec5dfcccb8f09c48))
* **mcp:** discovery tools (workspace/task/run/provider/profile) + server instructions ([#264](https://github.com/spacingmind/smind/issues/264)) ([6b4d15b](https://github.com/spacingmind/smind/commit/6b4d15b02cc9c072288cf9a063f85ebd082c8ff6))
* **mcp:** task_set_mode, task_options, task_set_option, task_wait wait-any (ADR-0019 [#6](https://github.com/spacingmind/smind/issues/6) guarded) ([#269](https://github.com/spacingmind/smind/issues/269)) ([45d7933](https://github.com/spacingmind/smind/commit/45d793331961e3e1ae5e361a08122f3c7bf98cc5))
* model selection on runs and profiles (ADR-0025) ([#272](https://github.com/spacingmind/smind/issues/272)) ([e4ec6b4](https://github.com/spacingmind/smind/commit/e4ec6b46e946e53fe0c96e2cd08c66f3db262338))
* native Windows daemon runtime parity (setup scripts, shutdown API, secret ACLs, claude.exe launcher) ([#310](https://github.com/spacingmind/smind/issues/310)) ([7a1dff2](https://github.com/spacingmind/smind/commit/7a1dff22f0c75a997198ed7f6f2b38129f0e6e22))
* per-run MCP servers indicator, light-theme logo tile, plan housekeeping ([#258](https://github.com/spacingmind/smind/issues/258)) ([5302f89](https://github.com/spacingmind/smind/commit/5302f8936dd446ce78f6b6557fc3e62b0de7c683))
* **queue:** structured cancel_kind on chat_queue items + Step 3 dogfood gap log ([#265](https://github.com/spacingmind/smind/issues/265)) ([c2d516d](https://github.com/spacingmind/smind/commit/c2d516d9f2a47fc34774518ef45f6b449b03895c))
* **quota:** account usage report types and Anthropic/ChatGPT fetchers (ADR-0028 PR-A1) ([#298](https://github.com/spacingmind/smind/issues/298)) ([3ea8f3b](https://github.com/spacingmind/smind/commit/3ea8f3b1140a9e872dbb1d435dc667a116774098))
* **quota:** passive rejection cooldown from upstream rate-limit headers (ADR-0028 PR-F) ([#308](https://github.com/spacingmind/smind/issues/308)) ([36aa220](https://github.com/spacingmind/smind/commit/36aa220770a2908427a54aaff39d532ace455849))
* **quota:** surface cooldowns in account.usage, CLI and UI; keep affinity on transient 429 ([#317](https://github.com/spacingmind/smind/issues/317)) ([86b7ca2](https://github.com/spacingmind/smind/commit/86b7ca25b6014998b07924db844f92bf539a7fc9))
* **quota:** usage poller with daemon-enforced call budget (ADR-0028 PR-A2) ([#302](https://github.com/spacingmind/smind/issues/302)) ([978a841](https://github.com/spacingmind/smind/commit/978a841944652f7055710d69e6a4923ae78bbe14))
* **release:** ship native Windows daemon binaries with every release ([#313](https://github.com/spacingmind/smind/issues/313)) ([38c2dd4](https://github.com/spacingmind/smind/commit/38c2dd4751a9f8ac55cdfadcf0ebe4574c79d7a5))
* **routing:** route around exhausted accounts from cached usage windows (ADR-0028 PR-B) ([#304](https://github.com/spacingmind/smind/issues/304)) ([15b89ca](https://github.com/spacingmind/smind/commit/15b89ca26baa07f73161b628854463387b17f768))
* **runs:** per-tree concurrent-run guard (orchestration.maxConcurrentRunsPerTree) ([#289](https://github.com/spacingmind/smind/issues/289)) ([26a31e1](https://github.com/spacingmind/smind/commit/26a31e1f53d482b51642007a1bc6c0483c03ab3f))
* task from base ref/branch/PR + task_archive with active-run guard ([#266](https://github.com/spacingmind/smind/issues/266)) ([d6dcd2a](https://github.com/spacingmind/smind/commit/d6dcd2a2456a44dc94bed965a39fc18c55fe0239))
* **web:** chat timeline rail and borderless messages ([#318](https://github.com/spacingmind/smind/issues/318)) ([f09df1b](https://github.com/spacingmind/smind/commit/f09df1b00d1b3870d76a73e5c44df49dce7988f7))
* **web:** combined provider + model picker (reference-style) ([#303](https://github.com/spacingmind/smind/issues/303)) ([4c8526c](https://github.com/spacingmind/smind/commit/4c8526cc591a6438b5282f5e4189160fb0180e7c))
* **web:** composer uses the server-side prompt queue (ADR-0021 §9) ([#259](https://github.com/spacingmind/smind/issues/259)) ([081c3a4](https://github.com/spacingmind/smind/commit/081c3a461549712d4ffec94e5a581fcd11170122))
* **web:** hover actions on chat messages ([#322](https://github.com/spacingmind/smind/issues/322)) ([8b06bfe](https://github.com/spacingmind/smind/commit/8b06bfeb2c1565d5d081e9fe2fbb74b74346f5a1))
* **web:** model picker, profile model field, run model chip, live model option (ADR-0025) ([#276](https://github.com/spacingmind/smind/issues/276)) ([683d14d](https://github.com/spacingmind/smind/commit/683d14dad4dddc1abeaeed4418a4a91615656fad))
* **web:** nested, collapsible task tree in the sidebar with attention rollup ([#293](https://github.com/spacingmind/smind/issues/293)) ([50b2c78](https://github.com/spacingmind/smind/commit/50b2c786644391d0cfd41ec0971304143488ff6e))
* **web:** optional plan-usage summary in the sidebar footer (ADR-0028 PR-D2) ([#315](https://github.com/spacingmind/smind/issues/315)) ([d55e654](https://github.com/spacingmind/smind/commit/d55e65470f7711d9882caa3ddd9a9a4b7b91d738))
* **web:** plan usage in each chat's context-usage hover (ADR-0028 PR-E) ([#309](https://github.com/spacingmind/smind/issues/309)) ([a4de74e](https://github.com/spacingmind/smind/commit/a4de74e1e2400760029568a3962f299580530f89))
* **web:** plan usage in Settings and a Usage modal (ADR-0028 PR-D1) ([#307](https://github.com/spacingmind/smind/issues/307)) ([4bf8edd](https://github.com/spacingmind/smind/commit/4bf8eddf46482e6a9c7d8881cdffc6c576c68f5e))
* **web:** settings as a full-screen screen with its own sidebar ([#297](https://github.com/spacingmind/smind/issues/297)) ([a8542ff](https://github.com/spacingmind/smind/commit/a8542ffc039013c55275bd5fe81da8b0c20c6cbc))
* **web:** sidebar footer actions, smoother resize/toggle, themed scrollbars ([#306](https://github.com/spacingmind/smind/issues/306)) ([5f614fb](https://github.com/spacingmind/smind/commit/5f614fb43d3275444e30da6bce1237d85fddb407))
* **web:** sidebar polish — single-line rows, scoped actions, keyboard, persistence ([#300](https://github.com/spacingmind/smind/issues/300)) ([6ea1985](https://github.com/spacingmind/smind/commit/6ea1985930971b62da86c12488c82eaa80bccecc))
* **web:** task header lineage (spawned-by, children strip, tree rollups) and archive confirm ([#295](https://github.com/spacingmind/smind/issues/295)) ([90409bc](https://github.com/spacingmind/smind/commit/90409bc296a4467e9542498be77d179a9ac1e2e3))
* **web:** usage in the UI — run pill, chat total, Settings → Usage (ADR-0020) ([#262](https://github.com/spacingmind/smind/issues/262)) ([2041b0f](https://github.com/spacingmind/smind/commit/2041b0f986b800268e344be4a862e9b09474e0f5))
* **web:** worktree setup scripts editor, task setup badge/log/retry, port chip (ADR-0024) ([#275](https://github.com/spacingmind/smind/issues/275)) ([6308f34](https://github.com/spacingmind/smind/commit/6308f34240b221134870a356d2a16d9c3bc258f1))
* **web:** reference-style app header and reference-style tabs ([#316](https://github.com/spacingmind/smind/issues/316)) ([1cbe6de](https://github.com/spacingmind/smind/commit/1cbe6de31cf0f54eeb9ced93e9576ae7f86bde2b))
* **web:** reference workbench-style composer ([#301](https://github.com/spacingmind/smind/issues/301)) ([3ffad8e](https://github.com/spacingmind/smind/commit/3ffad8ec9093fc4894b68daa725b9781cad59266))
* worktree setup/teardown scripts + per-task ports (ADR-0024) ([#270](https://github.com/spacingmind/smind/issues/270)) ([80823fb](https://github.com/spacingmind/smind/commit/80823fb0f1659a3e10e28d1b92d1710382fc0c08))
* **wsapi,mcp:** task.tree read model, task_tree and task_wait childrenOf ([#291](https://github.com/spacingmind/smind/issues/291)) ([7167736](https://github.com/spacingmind/smind/commit/71677361e9e0a9a7abebdbee80d5bffa8492e9db))
* **wsapi:** account.usage RPC/event, smind account usage, MCP account_usage (ADR-0028 PR-C) ([#305](https://github.com/spacingmind/smind/issues/305)) ([65059f6](https://github.com/spacingmind/smind/commit/65059f6d3e56c9523db5c1a8f68bd4da70498206))


### Bug Fixes

* **cli:** open the OAuth URL intact on Windows; stub the opener in tests ([#281](https://github.com/spacingmind/smind/issues/281)) ([e1b78a0](https://github.com/spacingmind/smind/commit/e1b78a0623f12cf3bbb12e5fff4de4560c8e6fb2))
* **desktop:** Windows tray/menu/Find/Ctrl+Q + devtools, theme, scrollbars, VS Code on WSL (QA W3/W4) ([#285](https://github.com/spacingmind/smind/issues/285)) ([1ec1e25](https://github.com/spacingmind/smind/commit/1ec1e256c5d9e9471fdbc9244475d457b68df28c))
* **desktop:** WSL daemon start + badge clears on permission resolved (Windows QA W1/W2) ([#283](https://github.com/spacingmind/smind/issues/283)) ([70dc67d](https://github.com/spacingmind/smind/commit/70dc67da361a9385976e9063d24565cc7aecc728))
* GLM pin 1.14.0, permission detail (daemon/CLI/MCP/web), task_wait state, stop note ([#271](https://github.com/spacingmind/smind/issues/271)) ([c09ee15](https://github.com/spacingmind/smind/commit/c09ee15287c2c80a9b104bf913e5af40c497b86c))
* **mcp:** dogfood fixes — task_status/task_logs blocker, task_wait ignorePermissionIds, review tools, CLI deny, promptFile ([#273](https://github.com/spacingmind/smind/issues/273)) ([0626d14](https://github.com/spacingmind/smind/commit/0626d14ce8b7918373b83616d9bb4aa40dbe66d6))
* terminal keeps shell keys, live runs via permission.pending, workspace context menu, CLI task approve (Windows QA) ([#284](https://github.com/spacingmind/smind/issues/284)) ([21ea3ad](https://github.com/spacingmind/smind/commit/21ea3ad063b6d08dfcd920998d50b9bc20dbf9e3))
* **ui:** send the terminal's fitted size on attach ([#282](https://github.com/spacingmind/smind/issues/282)) ([17d0c6a](https://github.com/spacingmind/smind/commit/17d0c6acc33a8df3f3dc66dfdbdcd8c5226cb508))
* **web:** distinguishable workspaces in the collapsed sidebar rail ([#314](https://github.com/spacingmind/smind/issues/314)) ([17caa07](https://github.com/spacingmind/smind/commit/17caa073c8c857369c02dcf92b94e8f87f2c5627))
* **web:** hide the normal end_turn stop reason in the run footer ([#326](https://github.com/spacingmind/smind/issues/326)) ([913448e](https://github.com/spacingmind/smind/commit/913448e66a85464d0da4183a3bf3b283448dd5ff))
* **web:** model/profile picker parity with a reference workbench ([#323](https://github.com/spacingmind/smind/issues/323)) ([6a8ba27](https://github.com/spacingmind/smind/commit/6a8ba2750e49daf8f1808ac4ed508d5bdba13e76))
* **web:** no gutter between the sidebar and the inset panel ([#321](https://github.com/spacingmind/smind/issues/321)) ([bafa216](https://github.com/spacingmind/smind/commit/bafa216ce91ed851e64d5319accc71e2b46287d8))
* **web:** one meta row above the chat (task total + lineage chips merged into the chat meta row) ([#324](https://github.com/spacingmind/smind/issues/324)) ([3a0c51a](https://github.com/spacingmind/smind/commit/3a0c51abcc9b092376e7cc03da650b6fa3329259))
* **web:** readable run footers ([#328](https://github.com/spacingmind/smind/issues/328)) ([2b25a3d](https://github.com/spacingmind/smind/commit/2b25a3de270cbacbedce6b0154426eeac7ffe429))
* **web:** sticky sidebar header, tighter indentation, quieter unread dots ([#320](https://github.com/spacingmind/smind/issues/320)) ([37abdf6](https://github.com/spacingmind/smind/commit/37abdf6973150729816e982c6802c46e7a130c32))
* **web:** unified live-run composer controls, quiet ACP noise, borderless permission dock ([#319](https://github.com/spacingmind/smind/issues/319)) ([594f372](https://github.com/spacingmind/smind/commit/594f3725acdc1c1c6fc400a03a47021076c8e7d0))

## [0.10.0](https://github.com/spacingmind/smind/compare/v0.9.1...v0.10.0) (2026-10-11)


### Features

* **cli:** smind mcp serve task_send with permission guard (ADR-0017 step 3) ([#246](https://github.com/spacingmind/smind/issues/246)) ([9be4864](https://github.com/spacingmind/smind/commit/9be48640a74eba43a1adef534ca590dc7247d8ff))
* **desktop:** black squircle macOS app icon ([#241](https://github.com/spacingmind/smind/issues/241)) ([e4a1aac](https://github.com/spacingmind/smind/commit/e4a1aacbb140ac9452f0124e7fed983e3799899a))
* **desktop:** desktop shortcuts and native menu actions (D3) ([#247](https://github.com/spacingmind/smind/issues/247)) ([ecf2f1a](https://github.com/spacingmind/smind/commit/ecf2f1ab53556623c91f964a56225428927c3605))
* **desktop:** macOS app — dmg, bundled daemon, Dock lifecycle ([#238](https://github.com/spacingmind/smind/issues/238)) ([0aff47c](https://github.com/spacingmind/smind/commit/0aff47cc10e4c97823912298f1b9483886a1941e))
* **desktop:** reveal/open-in-editor + badge (D4) ([#252](https://github.com/spacingmind/smind/issues/252)) ([c7d4afe](https://github.com/spacingmind/smind/commit/c7d4afef8fc2ec54c5e1150e81fcbf81173628f4))
* **desktop:** update the managed daemon only when no runs are in flight ([#243](https://github.com/spacingmind/smind/issues/243)) ([b37a9fd](https://github.com/spacingmind/smind/commit/b37a9fdc6df4a7a6a348219167056a101051e192))
* **desktop:** reference-style window chrome + no launch flash (D1) ([#237](https://github.com/spacingmind/smind/issues/237)) ([986bcc0](https://github.com/spacingmind/smind/commit/986bcc043bd7217d07e58d5fef7c82f8d6ad9035))
* per-chat prompt queue with whenBusy reject|queue|interrupt (ADR-0021) ([#248](https://github.com/spacingmind/smind/issues/248)) ([a499fa7](https://github.com/spacingmind/smind/commit/a499fa7c63a5ff51884152d68ff5e7b4a589db8a))
* per-run usage from agent events (ADR-0020, AC 1–6 + 8) ([#254](https://github.com/spacingmind/smind/issues/254)) ([8513efe](https://github.com/spacingmind/smind/commit/8513efe953994a9495eac4a856fb8cfeb9e34e0f))
* **proxy:** base-URL semantics, count_tokens, model-aware routing (ADR-0020 §5) ([#253](https://github.com/spacingmind/smind/issues/253)) ([6bfdeae](https://github.com/spacingmind/smind/commit/6bfdeae63af0166ea87ee64129c858370218d4a1))
* **taskrunner:** hand configured MCP servers to ACP and Claude-native agents (ADR-0018 steps 3-5, 8) ([#251](https://github.com/spacingmind/smind/issues/251)) ([55ef1da](https://github.com/spacingmind/smind/commit/55ef1dafd93633c50963d5fd52bef8e7e199997a))
* **terminal:** native Windows terminal backend with own ConPTY wrapper (ADR-0022) ([#245](https://github.com/spacingmind/smind/issues/245)) ([da05483](https://github.com/spacingmind/smind/commit/da054831707b33ed3d45ed74116e99cb86669092))
* **ui:** Settings section for MCP servers (ADR-0018 step 7) ([#250](https://github.com/spacingmind/smind/issues/250)) ([6d9aa04](https://github.com/spacingmind/smind/commit/6d9aa0438f37ed349ab6e726d74282b88bed8a46))
* **web:** desktop build drops webview-isms (D2) ([#240](https://github.com/spacingmind/smind/issues/240)) ([0c42566](https://github.com/spacingmind/smind/commit/0c42566bcbd17b486460cdc42468ecdeb2562f35))


### Bug Fixes

* **taskrunner:** pass Claude-native MCP config via 0600 temp file, not argv ([#255](https://github.com/spacingmind/smind/issues/255)) ([9e4432f](https://github.com/spacingmind/smind/commit/9e4432fe4cf76538cf2391179de9fe37533ed1bd))

## [0.9.1](https://github.com/spacingmind/smind/compare/v0.9.0...v0.9.1) (2026-10-08)


### Bug Fixes

* **relay:** SCRAM-style admission proof, bounded relay state, Go handshake key pin ([#235](https://github.com/spacingmind/smind/issues/235)) ([fdac9f4](https://github.com/spacingmind/smind/commit/fdac9f40dc1b35b92a71218294aeb255bbe26998))

## [0.9.0](https://github.com/spacingmind/smind/compare/v0.8.0...v0.9.0) (2026-10-08)


### ⚠ BREAKING CHANGES

* the approvalPolicy wire field, run.setApprovalPolicy, and the --approval-policy CLI flag are removed.

### Features

* add install.sh for one-line Linux/macOS install ([#233](https://github.com/spacingmind/smind/issues/233)) ([4dc51e4](https://github.com/spacingmind/smind/commit/4dc51e4f1692f5d17f0609dd4cd5f3d2a1228b0e))
* **cli:** smind mcp serve task_wait + task_stop + stdio e2e (ADR-0017 steps 4, 5, 7) ([#228](https://github.com/spacingmind/smind/issues/228)) ([83c7eb1](https://github.com/spacingmind/smind/commit/83c7eb1165d61fb79521a8409916cf8b74a7afc3))
* **cli:** smind mcp serve with read-only MCP tools (ADR-0017 steps 1-2) ([#223](https://github.com/spacingmind/smind/issues/223)) ([63aafc3](https://github.com/spacingmind/smind/commit/63aafc3dc71f12a774c992570b1f058cb44770d6))
* mcp_servers wsapi + events + CLI with secret redaction (ADR-0018 step 2) ([#230](https://github.com/spacingmind/smind/issues/230)) ([b738680](https://github.com/spacingmind/smind/commit/b7386801906aaeb4f0beced973d728b93b8023d0))
* **server:** per-request proxy request_log with token usage (M1) ([#226](https://github.com/spacingmind/smind/issues/226)) ([114e348](https://github.com/spacingmind/smind/commit/114e3484fe5b1c76424b457a5e07da0e98f771ff))
* **store:** mcp_servers table, CRUD, and mcpservers.Registry (ADR-0018 step 1) ([#222](https://github.com/spacingmind/smind/issues/222)) ([d27b699](https://github.com/spacingmind/smind/commit/d27b699eea944aed38e059ff07ed05071820bd81))
* task parent/child hierarchy + MCP parent params + depth guard ([#229](https://github.com/spacingmind/smind/issues/229)) ([63a4f15](https://github.com/spacingmind/smind/commit/63a4f15337329152ab5673951f14f25d38a7881b))


### Bug Fixes

* **taskrunner:** stopped runs keep their agent session (O1) ([#232](https://github.com/spacingmind/smind/issues/232)) ([1454329](https://github.com/spacingmind/smind/commit/1454329a74c9bbd0022619c3a4f85db1a7c11f90))


### Code Refactoring

* replace ApprovalPolicy with provider-native permission modes (ADR-0019) ([#231](https://github.com/spacingmind/smind/issues/231)) ([16927b9](https://github.com/spacingmind/smind/commit/16927b93df7ebf0a66629fd9e9ec4d7770a8e054))

## [0.8.0](https://github.com/spacingmind/smind/compare/v0.7.0...v0.8.0) (2026-09-27)


### Features

* **acp:** GLM session config options end to end (thinking-level fix) ([#147](https://github.com/spacingmind/smind/issues/147)) ([f684425](https://github.com/spacingmind/smind/commit/f6844250ce0aa95cfb688941b4259df46e32cf6c))
* agent profiles stored in the daemon (ADR-0014) ([#200](https://github.com/spacingmind/smind/issues/200)) ([482d4c5](https://github.com/spacingmind/smind/commit/482d4c531886713a39bdd831c629303f70ff9bab))
* **cli:** render + answer pending permission requests; relay admission ADR ([#144](https://github.com/spacingmind/smind/issues/144)) ([165e8b7](https://github.com/spacingmind/smind/commit/165e8b783c42e2b5b529bb1d3d22231d0f4c9f2b))
* **cli:** task send --chat, task chat ls/new/rename/archive, task runs (ADR-0016 P4) ([#213](https://github.com/spacingmind/smind/issues/213)) ([0e2e0b7](https://github.com/spacingmind/smind/commit/0e2e0b7d1cd4197667f0dc94492312d70d950701))
* **daemon:** version signal — build stamp, smind --version, /healthz version ([#195](https://github.com/spacingmind/smind/issues/195)) ([17b9e94](https://github.com/spacingmind/smind/commit/17b9e9440f9982da48b233035237e8024abbee71))
* **desktop:** app-managed local daemon — install, update & restart (ADR-0013 part D2) ([#201](https://github.com/spacingmind/smind/issues/201)) ([9cd80a8](https://github.com/spacingmind/smind/commit/9cd80a875cf52be3e21568989b7f934ce06a4e66))
* **desktop:** bundled UI behind a loopback proxy + connection list (ADR-0013 part 1) ([#196](https://github.com/spacingmind/smind/issues/196)) ([2d398e9](https://github.com/spacingmind/smind/commit/2d398e91e472d4c1c38973f1f88230b7c529781a))
* **desktop:** relay transport in Rust over native gRPC (ADR-0013 part C) ([#199](https://github.com/spacingmind/smind/issues/199)) ([03132bc](https://github.com/spacingmind/smind/commit/03132bc092df75fed150886ce67d920a2be14c7a))
* **desktop:** Tauri 2 desktop shell + native quick wins; ADR-0012/0013 ([#194](https://github.com/spacingmind/smind/issues/194)) ([2c9a511](https://github.com/spacingmind/smind/commit/2c9a5115a624d74ed6b1a5e6feed89c389ccea60))
* mid-run approval-policy switching + retry with higher effort ([#172](https://github.com/spacingmind/smind/issues/172)) ([301f36c](https://github.com/spacingmind/smind/commit/301f36c404c39af6ecac27b5fc990d42a882d80d))
* mobile app milestone 1 — daemon↔relay bridge, grpc-web, Expo E2EE client ([#175](https://github.com/spacingmind/smind/issues/175)) ([906d2a9](https://github.com/spacingmind/smind/commit/906d2a9c3bf66c78d04ad87cdae37f2f651333bc))
* **mobile:** adopt @expo/ui for native controls ([#183](https://github.com/spacingmind/smind/issues/183)) ([b6e2c56](https://github.com/spacingmind/smind/commit/b6e2c569e1c1ba92445761eede6f9999220f77d4))
* **mobile:** design-token foundation + agent-run UI polish ([#181](https://github.com/spacingmind/smind/issues/181)) ([5a0cf3b](https://github.com/spacingmind/smind/commit/5a0cf3b1060a5ae93bafdac5b87a24ba71845030))
* **mobile:** persistent RPC client + workspace/task navigation + realtime timeline ([#176](https://github.com/spacingmind/smind/issues/176)) ([50e618d](https://github.com/spacingmind/smind/commit/50e618d158678e9acc5539bc1091d495e64fb49b))
* **mobile:** send a follow-up prompt + approve/deny live permission requests ([#178](https://github.com/spacingmind/smind/issues/178)) ([212fbfd](https://github.com/spacingmind/smind/commit/212fbfd0011f9ae75ec13fe71ec96faf6b3cc732))
* per-account base_url upstream routing ([#140](https://github.com/spacingmind/smind/issues/140)) ([5db2643](https://github.com/spacingmind/smind/commit/5db264303110311dac6ba6ff47245cf9fc0ad532))
* **relay:** Phase 3 crypto core — X25519 keypair, pairing offer + QR, E2EE handshake, replay, rotation ([#145](https://github.com/spacingmind/smind/issues/145)) ([333e043](https://github.com/spacingmind/smind/commit/333e0437e2e8dd4744b9ec7d3c7b3dfa36766a49))
* **relay:** self-hostable E2EE relay server + daemon-side client (Phase 3 relay half) ([#148](https://github.com/spacingmind/smind/issues/148)) ([76d9f2c](https://github.com/spacingmind/smind/commit/76d9f2c0a5e8d45355121dddc6829dd9ba11ae7f))
* Settings → Providers + account rename/updateCredential/remove (ADR-0015) ([#202](https://github.com/spacingmind/smind/issues/202)) ([2325b5b](https://github.com/spacingmind/smind/commit/2325b5be777b9b35d1a5e61feb801dfca26ee172))
* **tasks:** add task.move -- reassign a task to a different space ([#170](https://github.com/spacingmind/smind/issues/170)) ([fd0f6b5](https://github.com/spacingmind/smind/commit/fd0f6b5c1e82ecfbf2fefd6bf7d2c7953df3c21c))
* **web:** actionable notifications + sidebar triage (a reference workbench parity) ([#186](https://github.com/spacingmind/smind/issues/186)) ([fabf4b8](https://github.com/spacingmind/smind/commit/fabf4b8e95d95956414e868ebceaeb069b445fa1))
* **web:** calm technical console visual-identity pass + dropdown/resize/truncation fixes ([#152](https://github.com/spacingmind/smind/issues/152)) ([e903306](https://github.com/spacingmind/smind/commit/e9033062e234f9b824b0973a3db5ef5d683579eb))
* **web:** chord shortcuts, pane/tab keyboard actions, Settings → Shortcuts ([#190](https://github.com/spacingmind/smind/issues/190)) ([87c62dc](https://github.com/spacingmind/smind/commit/87c62dcbc444f5cf3de248ea08bc73ae2042935c))
* **web:** dogfood polish — flexible tabs, composer card, settings screen ([#158](https://github.com/spacingmind/smind/issues/158)) ([bf8a5b1](https://github.com/spacingmind/smind/commit/bf8a5b1f58128f075f91e700d0a1770413b5b520))
* **web:** Find in chat, file and terminal (a reference workbench 0.9 parity) ([#187](https://github.com/spacingmind/smind/issues/187)) ([d2f2e80](https://github.com/spacingmind/smind/commit/d2f2e80cf32ee3186cb36214a152a00b42960daa))
* **web:** first brand identity -- logo + cyan accent color ([#168](https://github.com/spacingmind/smind/issues/168)) ([808a168](https://github.com/spacingmind/smind/commit/808a1682d1e492a47d56772716e65647ccb0d4db))
* **web:** move task to space, per-provider full-access approval, thinking-level controls ([#171](https://github.com/spacingmind/smind/issues/171)) ([d652ccd](https://github.com/spacingmind/smind/commit/d652ccd90a012534adeea94643c60ea4fcfec934))
* **web:** multiple chat tabs per task — New chat, rename, archive, per-chat composer (ADR-0016 P3) ([#214](https://github.com/spacingmind/smind/issues/214)) ([41fb6e2](https://github.com/spacingmind/smind/commit/41fb6e23dfaced3c5b9e2c444a29a08d6cd1ac95))
* **web:** pane split-tree -- hook port, split affordance, recursive renderer (Items 2-4) ([#162](https://github.com/spacingmind/smind/issues/162)) ([923908a](https://github.com/spacingmind/smind/commit/923908abb4ad9ba351de0b00fd96f16056e04869))
* **web:** pane split-tree full parity -- 4-direction split, drag-to-split, exact-pane + (Items 7-9) ([#165](https://github.com/spacingmind/smind/issues/165)) ([96fad62](https://github.com/spacingmind/smind/commit/96fad62fe22aed2a3b8633a2b5af271194accb18))
* **web:** port a reference workbench's split-tree module (Item 1) ([#161](https://github.com/spacingmind/smind/issues/161)) ([72d955d](https://github.com/spacingmind/smind/commit/72d955dfba974ce22acd407e8cb732183feb7941))
* **web:** recent-paths quick-jump in the new-workspace folder picker ([#167](https://github.com/spacingmind/smind/issues/167)) ([77b8053](https://github.com/spacingmind/smind/commit/77b8053446ec92ce7e2864e5122331e967c9f73f))
* **web:** run-config IA — agents toolbar, header pill, settings regroup, palette ([#203](https://github.com/spacingmind/smind/issues/203)) ([7061f9a](https://github.com/spacingmind/smind/commit/7061f9adbd9d1f180083ed6a6de68cd9c7ab2204))
* **web:** Reference visual parity P1 — design system (tokens, text-ui-* scale, primitives) ([#197](https://github.com/spacingmind/smind/issues/197)) ([5e964d0](https://github.com/spacingmind/smind/commit/5e964d047783c07d9b22368702ae721061ca3e34))
* **web:** Reference visual parity P2 — app shell frames + sidebar ([#207](https://github.com/spacingmind/smind/issues/207)) ([fa85410](https://github.com/spacingmind/smind/commit/fa854107a379c26619f1bbae8535c1c2426071ee))
* **web:** Reference visual parity P3 — timeline, composer, tool & permission cards ([#208](https://github.com/spacingmind/smind/issues/208)) ([0534493](https://github.com/spacingmind/smind/commit/05344939b1199ddc342a5242867ef41ad748dfe1))
* **web:** Reference visual parity P4 — diff/git, terminal, files, settings ([#209](https://github.com/spacingmind/smind/issues/209)) ([1e3029f](https://github.com/spacingmind/smind/commit/1e3029fc39f9c1103a1e1932cbcb5805ef82f08d))
* wire per-account base_url through CLI, wsapi, and UI ([#142](https://github.com/spacingmind/smind/issues/142)) ([4f86d06](https://github.com/spacingmind/smind/commit/4f86d0639ce267e500a43938a72058586ed6c89d))


### Bug Fixes

* **desktop:** stop flashing console windows and add Windows Desktop shortcut ([#216](https://github.com/spacingmind/smind/issues/216)) ([a42ab24](https://github.com/spacingmind/smind/commit/a42ab24384902ee55909c0518c7e260e1ded0b7c))
* **desktop:** use the smind logo for app/tray/shortcut icons (was Expo's placeholder) ([#217](https://github.com/spacingmind/smind/issues/217)) ([e84cb08](https://github.com/spacingmind/smind/commit/e84cb081e3c03da047d65e7e5dbbe7665d5c5f29))
* e2ee post-handshake cancel race; proxy aborts truncated upstream streams; CI flake ([#205](https://github.com/spacingmind/smind/issues/205)) ([0f1310e](https://github.com/spacingmind/smind/commit/0f1310e88fae41e8660f57fd1c378a2aa15a70c9))
* **mobile:** render TasksScreen empty state ([#193](https://github.com/spacingmind/smind/issues/193)) ([2da6d5f](https://github.com/spacingmind/smind/commit/2da6d5f5647009eb9fd762296570c3f3221bf033))
* root-cause two CI flakes (relay client reconnect, taskrunner fake Claude CLI) ([#204](https://github.com/spacingmind/smind/issues/204)) ([fd4444d](https://github.com/spacingmind/smind/commit/fd4444db231e3f6d21dfeffd6f183f5603968de1))
* **runs:** record claude-native permission cancellation + raise CLI dialog deadline ([#153](https://github.com/spacingmind/smind/issues/153)) ([f8586e4](https://github.com/spacingmind/smind/commit/f8586e4a8933ab8025b1a09b47ae6b4900cf198d))
* **taskrunner:** resume agent sessions so follow-up prompts keep context (ADR-0016 P2) ([#211](https://github.com/spacingmind/smind/issues/211)) ([b951d27](https://github.com/spacingmind/smind/commit/b951d27d762a88135673020623aeaafe0eb418f8))
* **web:** icon-collapsed sidebar no longer leaves dead space ([#166](https://github.com/spacingmind/smind/issues/166)) ([7c1bb27](https://github.com/spacingmind/smind/commit/7c1bb27ab16b111bca1cb9da8c2a2a8061cf36f8))
* **web:** make the resizable-panel drag actually work ([#146](https://github.com/spacingmind/smind/issues/146)) ([d1235c6](https://github.com/spacingmind/smind/commit/d1235c67f53a876aad4170e163e53817553ec713))
* **web:** rename input loses focus to Radix's own dismiss-focus restoration ([#215](https://github.com/spacingmind/smind/issues/215)) ([6fcf6ce](https://github.com/spacingmind/smind/commit/6fcf6cec7e997e5a4b25a504c8468a52562a4ad4))
* **web:** seed only the Chat tab on first task visit ([#159](https://github.com/spacingmind/smind/issues/159)) ([f60abbc](https://github.com/spacingmind/smind/commit/f60abbcba6ebf1a4524f935f69a30cf8c5d47f70))
* **web:** show a raw event's real ACP kind, not the generic "raw" label ([#173](https://github.com/spacingmind/smind/issues/173)) ([f48e704](https://github.com/spacingmind/smind/commit/f48e704144199ca3b1768f3597ea642598934f26))
* **web:** taller composer, no static border on the input card ([#169](https://github.com/spacingmind/smind/issues/169)) ([0af53b3](https://github.com/spacingmind/smind/commit/0af53b32e8d34a4cc268a2ef1abc57a851f64805))

## [0.7.0](https://github.com/spacingmind/smind/compare/v0.6.0...v0.7.0) (2026-09-15)


### Features

* add Codex (OpenAI) as a native third-party provider ([#40](https://github.com/spacingmind/smind/issues/40)) ([03fd0aa](https://github.com/spacingmind/smind/commit/03fd0aa0a96ae57193b7a3511166f523f915c604))
* add Kimi as a second ACP-speaking provider ([#39](https://github.com/spacingmind/smind/issues/39)) ([118419d](https://github.com/spacingmind/smind/commit/118419ddb2c75aa43fe98c7753fc88543680e5ff))
* merge account CLI and unified task dev hot reload ([#49](https://github.com/spacingmind/smind/issues/49)) ([0335bf4](https://github.com/spacingmind/smind/commit/0335bf41a08867bd1761f0584e7a532786796b08))
* persist run/conversation history so it survives a daemon restart ([#38](https://github.com/spacingmind/smind/issues/38)) ([e8ee22a](https://github.com/spacingmind/smind/commit/e8ee22a3cb86ccbdf90f9da397cab7f8c6e13f67))
* **store:** add terminal_sessions persistence ([0e3e59a](https://github.com/spacingmind/smind/commit/0e3e59acd2c9abe220fc908fed221b6ceddb11fc))
* **terminal:** survive a daemon restart, mirroring internal/runs ([640d80e](https://github.com/spacingmind/smind/commit/640d80e78e3d3b9a76dcefa648fac80d61e5ab06))
* **ui:** Item 21 — real responsive/compact shell layout ([#134](https://github.com/spacingmind/smind/issues/134)) ([4565837](https://github.com/spacingmind/smind/commit/45658376418eb39fa6a6b76a3d6f533143d3d6e2))
* **web:** add WsClient onClose hook and a browser reconnect wrapper ([7a638e4](https://github.com/spacingmind/smind/commit/7a638e4baf20114d2952d6abe9e32de02528ec2c))
* **web:** drive App.tsx's connection status from real socket events ([97fa3ab](https://github.com/spacingmind/smind/commit/97fa3abee4f3b9393963cc09840a045b43a72d7c))
* **web:** editor preview pane (markdown, svg, sandboxed html) ([#51](https://github.com/spacingmind/smind/issues/51)) ([b98d26f](https://github.com/spacingmind/smind/commit/b98d26ffcdc5edbbcfe9cd83b777d7253a654b6e))
* **web:** file conflict detection with reload/overwrite ([#62](https://github.com/spacingmind/smind/issues/62)) ([114800c](https://github.com/spacingmind/smind/commit/114800ca562bbb6fcbe143308588db4ef59963e4))
* **web:** live UI on event subscriptions ([#59](https://github.com/spacingmind/smind/issues/59)) ([7c4e881](https://github.com/spacingmind/smind/commit/7c4e8815fe021f5882e543a06a4d1072e808427e))
* **web:** per-file staging and commit flow ([#61](https://github.com/spacingmind/smind/issues/61)) ([43adcb3](https://github.com/spacingmind/smind/commit/43adcb33f9dad05b45763ed5f075dade0c65651f))
* **web:** provider dropdown from provider.list ([#60](https://github.com/spacingmind/smind/issues/60)) ([d5a2e2d](https://github.com/spacingmind/smind/commit/d5a2e2d2e2fd33fcea19313dfaf12785d2d41fb1))
* **web:** resync TaskDetailPane/TerminalPane after a reconnect ([cf8550c](https://github.com/spacingmind/smind/commit/cf8550c571d2547488a747445d6aaadf4325b5f0))
* **web:** tab registry with per-task scoping and attention badges ([#53](https://github.com/spacingmind/smind/issues/53)) ([e1141ad](https://github.com/spacingmind/smind/commit/e1141adfb7b632c5ce2939693e08810c953eb182))
* **wsapi:** event subscription RPC ([#54](https://github.com/spacingmind/smind/issues/54)) ([6947ba8](https://github.com/spacingmind/smind/commit/6947ba840b8e89dce62b9ec4a5ddf2f3a213086f))
* **wsapi:** thread store persistence into terminal.Registry construction ([bc0a893](https://github.com/spacingmind/smind/commit/bc0a89374c8be63686fe92cc1694d517710a8316))


### Bug Fixes

* kill in-flight run.start subprocesses on daemon shutdown ([#37](https://github.com/spacingmind/smind/issues/37)) ([93e8633](https://github.com/spacingmind/smind/commit/93e8633828c7fad0b803f56e6b6ae1cabafcbd14))
* persist a run's terminal status before it becomes visible in memory ([#42](https://github.com/spacingmind/smind/issues/42)) ([7933bd6](https://github.com/spacingmind/smind/commit/7933bd6275182df72fef98066e816e3ec3d89a7c))
* restore release metadata (manifest + changelog) accidentally reverted by the master rebase promotion ([8be6722](https://github.com/spacingmind/smind/commit/8be67227617e78649c608943d12205d505c558cc))
* **terminal:** close checkpoint/finish write race and reap zombies on Create failure ([6d9ff5b](https://github.com/spacingmind/smind/commit/6d9ff5b5539fa88da84d075920ac8af94ad87fd2))
* **ui:** wire the two missing Item 6 side-dock entry points, add the promised terminal detach-not-stop test ([#133](https://github.com/spacingmind/smind/issues/133)) ([cc79922](https://github.com/spacingmind/smind/commit/cc79922793ef3504173667c25f7203c8940f90c6))
* **web:** handleClose must reset lastTerminalIdRef, not just terminalId ([59079b9](https://github.com/spacingmind/smind/commit/59079b9496f922a4dbb8f5927ed689f5ec460cbf))
* **web:** isolate one throwing onClose callback from its siblings ([bc60060](https://github.com/spacingmind/smind/commit/bc60060de4b3805f0980626f47c2b4c189c67731))
* **workspace:** checkpoint task work before archiving ([#52](https://github.com/spacingmind/smind/issues/52)) ([f5233a1](https://github.com/spacingmind/smind/commit/f5233a180a29a526f91fabc5e0a697e4d3f84dba))

## [0.6.0](https://github.com/spacingmind/smind/compare/v0.5.0...v0.6.0) (2026-09-15)


### Features

* **accounts:** browser-based OAuth login for anthropic/openai accounts ([#70](https://github.com/spacingmind/smind/issues/70)) ([d213ac8](https://github.com/spacingmind/smind/commit/d213ac8253fed5c9948b0d382af0434ebc8cda18))
* add Codex (OpenAI) as a native third-party provider ([#40](https://github.com/spacingmind/smind/issues/40)) ([d6ac499](https://github.com/spacingmind/smind/commit/d6ac4990635fbb2e392929acc387577c09ea46f5))
* add Kimi as a second ACP-speaking provider ([#39](https://github.com/spacingmind/smind/issues/39)) ([f6c884c](https://github.com/spacingmind/smind/commit/f6c884c9a02f747e392aae8ec47c4e748448a899))
* **cli:** smind account test &lt;provider&gt; wraps provider.test ([#104](https://github.com/spacingmind/smind/issues/104)) ([f7c2766](https://github.com/spacingmind/smind/commit/f7c276648959164359ab44a34b3c213fd1c5423d))
* **cli:** task send --approval-policy flag + plan notes ([#97](https://github.com/spacingmind/smind/issues/97)) ([e69c507](https://github.com/spacingmind/smind/commit/e69c507cf6b8e4bf344f1a6e8e3da8f5f430e205))
* delete workspace/space (removes smind's tracking only, never on-disk) ([#73](https://github.com/spacingmind/smind/issues/73)) ([0c2b3f4](https://github.com/spacingmind/smind/commit/0c2b3f4e9560659d9c2b097be4ac46bef23ac9ed))
* merge account CLI and unified task dev hot reload ([#49](https://github.com/spacingmind/smind/issues/49)) ([50e1a6c](https://github.com/spacingmind/smind/commit/50e1a6c402382a9f80105cb1c9111e8fa480da02))
* persist run/conversation history so it survives a daemon restart ([#38](https://github.com/spacingmind/smind/issues/38)) ([60bbc28](https://github.com/spacingmind/smind/commit/60bbc282d00ef1048018eca0e093e42b36ef88b3))
* **store:** add terminal_sessions persistence ([6634490](https://github.com/spacingmind/smind/commit/663449017bea170986cc18b41a8b70f84ef8136c))
* **store:** PRAGMA-checked additive migration for pre-existing DBs ([#100](https://github.com/spacingmind/smind/issues/100)) ([d45a287](https://github.com/spacingmind/smind/commit/d45a287978a5f67809aef01b8a142f9ccc07a2e4))
* **taskrunner,wsapi,web:** derive accounts-dialog provider list from provider.list (Item 7d) ([#102](https://github.com/spacingmind/smind/issues/102)) ([c971d6b](https://github.com/spacingmind/smind/commit/c971d6b2dd75c7771da8003d85c479075b3da7ec))
* **taskrunner,wsapi,web:** surface CLI-kind providers (GLM) in accounts dialog (Item 7b) ([#99](https://github.com/spacingmind/smind/issues/99)) ([43a5196](https://github.com/spacingmind/smind/commit/43a5196e9c9873c2321b98837064ca49dd970986))
* **taskrunner:** add approval-policy + permission-request timeout (Items 1+2) ([#93](https://github.com/spacingmind/smind/issues/93)) ([0ca93fb](https://github.com/spacingmind/smind/commit/0ca93fb8ff2d86f8e7384e9d92c5eb8b31600165))
* **taskrunner:** allowlist local git add/commit under auto-safe ([#109](https://github.com/spacingmind/smind/issues/109)) ([3898fcc](https://github.com/spacingmind/smind/commit/3898fcc050fb49c4e5dc9effd4890f276c93d1ff))
* **taskrunner:** extract shell commands from ACP execute tool calls ([#119](https://github.com/spacingmind/smind/issues/119)) ([ffd07b1](https://github.com/spacingmind/smind/commit/ffd07b15fe23813e148651bd88206ff64befe65f))
* **taskrunner:** preserve unknown ACP session-update kinds as raw events ([#126](https://github.com/spacingmind/smind/issues/126)) ([d2e8d0a](https://github.com/spacingmind/smind/commit/d2e8d0a40558056cdfbfa2fe9c781562422e00f3))
* **terminal:** survive a daemon restart, mirroring internal/runs ([97b8601](https://github.com/spacingmind/smind/commit/97b86016eabb30e067eb929bbb41d89806347ca0))
* **ui:** design tokens, dark mode, primitives + structured/lifecycle events (Items 1,2,7,16) ([#120](https://github.com/spacingmind/smind/issues/120)) ([b421b09](https://github.com/spacingmind/smind/commit/b421b096525f3805c43adc83032d3da282201585))
* **ui:** surface permission_resolved's reason in the timeline ([#125](https://github.com/spacingmind/smind/issues/125)) ([bcf2962](https://github.com/spacingmind/smind/commit/bcf296219c9eb0e2f61e4f13d3a835c5fbf89bb0))
* **ui:** Track A — shell (keyboard, palette, routing, splits, responsive) ([#124](https://github.com/spacingmind/smind/issues/124)) ([728a5db](https://github.com/spacingmind/smind/commit/728a5db65fb1d718d24b61f171695af46786a5d3))
* **ui:** Track B — structured timeline, tool-call cards, composer v2, permissions v2 ([#122](https://github.com/spacingmind/smind/issues/122)) ([7b75b1e](https://github.com/spacingmind/smind/commit/7b75b1edbceb0bcd872c1ffb96ff847274b9a147))
* **ui:** Track C — panes (file explorer/editor, diff/review, terminal, quick-open) ([#123](https://github.com/spacingmind/smind/issues/123)) ([b07acce](https://github.com/spacingmind/smind/commit/b07accec0d1fd137d641fd85194ec03970c15d04))
* **ui:** Track D — settings screen, accounts v2, quota (Items 13-15) ([#127](https://github.com/spacingmind/smind/issues/127)) ([1507384](https://github.com/spacingmind/smind/commit/1507384832aecf1ebcb6e8047b3f7c75a8e4160a))
* **ui:** Track D — sidebar signal, settings, accounts v2, quota ([#121](https://github.com/spacingmind/smind/issues/121)) ([89e31bb](https://github.com/spacingmind/smind/commit/89e31bb3bb2313ad293c3a467c2e02d450e45c8a))
* **web:** add WsClient onClose hook and a browser reconnect wrapper ([7baea05](https://github.com/spacingmind/smind/commit/7baea0535b26a442980f302e045a2f14209b795f))
* **web:** approval-policy selector in run-start prompt form (Item 7a) ([#98](https://github.com/spacingmind/smind/issues/98)) ([15bc3d0](https://github.com/spacingmind/smind/commit/15bc3d052b21102121e96ed3e31ac6f44882a6ca))
* **web:** CRUD UI for workspace/space/task create, archive, accounts ([#69](https://github.com/spacingmind/smind/issues/69)) ([d3ee082](https://github.com/spacingmind/smind/commit/d3ee082f9745d6a6f0e8706bdc67bce53ac52dc0))
* **web:** drive App.tsx's connection status from real socket events ([fd97f12](https://github.com/spacingmind/smind/commit/fd97f12333fc77b8ce4e8a70d447b77595e019a0))
* **web:** editor preview pane (markdown, svg, sandboxed html) ([#51](https://github.com/spacingmind/smind/issues/51)) ([5a520ff](https://github.com/spacingmind/smind/commit/5a520ff0d20972c9e141a0a674065a393c4c2977))
* **web:** file conflict detection with reload/overwrite ([#62](https://github.com/spacingmind/smind/issues/62)) ([0839cf5](https://github.com/spacingmind/smind/commit/0839cf578625ba967169387199073d58d4eae22e))
* **web:** live UI on event subscriptions ([#59](https://github.com/spacingmind/smind/issues/59)) ([fda2c5b](https://github.com/spacingmind/smind/commit/fda2c5b9e78337a4a1145e23e77a6bf73d2796dd))
* **web:** per-file staging and commit flow ([#61](https://github.com/spacingmind/smind/issues/61)) ([7a2fb9b](https://github.com/spacingmind/smind/commit/7a2fb9bd851060a8b9066429caee9a343b59e0e6))
* **web:** pin permission card near composer, attention notifications, resizable layout (Items 3, 4, 6) ([#94](https://github.com/spacingmind/smind/issues/94)) ([9454f33](https://github.com/spacingmind/smind/commit/9454f33c254b97877d8808287a1a098105e7f1d9))
* **web:** provider dropdown from provider.list ([#60](https://github.com/spacingmind/smind/issues/60)) ([e53d6d8](https://github.com/spacingmind/smind/commit/e53d6d880b5ef2d47efe778dc1c326914b907524))
* **web:** resync TaskDetailPane/TerminalPane after a reconnect ([fe9b995](https://github.com/spacingmind/smind/commit/fe9b995bd5b54e128e784aabe31626a4b6237fd2))
* **web:** server-side folder picker for New workspace's Path field ([#72](https://github.com/spacingmind/smind/issues/72)) ([1caab67](https://github.com/spacingmind/smind/commit/1caab675fb4ebb2f5df9a0324407243a77dea9fe))
* **web:** tab registry with per-task scoping and attention badges ([#53](https://github.com/spacingmind/smind/issues/53)) ([7df8514](https://github.com/spacingmind/smind/commit/7df851426b3318028e8f4c2119ce4f868fe42215))
* **workspace,wsapi,web:** task.createPr RPC + Create PR button in diff view (Item 5) ([#96](https://github.com/spacingmind/smind/issues/96)) ([d3e9fed](https://github.com/spacingmind/smind/commit/d3e9fed8bca5aff0b3c7ee92b192fa7f34ca7bc6))
* **wsapi,web:** provider.test diagnostic RPC + health status and Test button in accounts dialog (Item 7c) ([#101](https://github.com/spacingmind/smind/issues/101)) ([c50b2a9](https://github.com/spacingmind/smind/commit/c50b2a91abe9fb1a8a30938d883d469b76d4e03c))
* **wsapi:** event subscription RPC ([#54](https://github.com/spacingmind/smind/issues/54)) ([3fda4ec](https://github.com/spacingmind/smind/commit/3fda4ecbc801e64b3ac2868f2186c64d1f1aec5d))
* **wsapi:** thread store persistence into terminal.Registry construction ([f1c6a6f](https://github.com/spacingmind/smind/commit/f1c6a6ff032215540b257c0972e6367c3decca76))


### Bug Fixes

* **accounts:** accept epoch-millis/seconds expires_at in OAuthCredential import ([#77](https://github.com/spacingmind/smind/issues/77)) ([b3230df](https://github.com/spacingmind/smind/commit/b3230dfc6fbe1456f881cc6205d55963c1d66aaa))
* kill in-flight run.start subprocesses on daemon shutdown ([#37](https://github.com/spacingmind/smind/issues/37)) ([210d14c](https://github.com/spacingmind/smind/commit/210d14c2cf7daccd5cc28702c5533cc623366696))
* persist a run's terminal status before it becomes visible in memory ([#42](https://github.com/spacingmind/smind/issues/42)) ([46d9ec5](https://github.com/spacingmind/smind/commit/46d9ec575582ee9250567464894f7c98282b9736))
* **store:** empty lists must marshal as [], never null (fresh-install crash) ([#68](https://github.com/spacingmind/smind/issues/68)) ([06bd802](https://github.com/spacingmind/smind/commit/06bd802dbe3eebcba84f1399c4fb4d6e6e79459c))
* **taskrunner:** allowlist task test/lint/build for auto-safe runs ([#105](https://github.com/spacingmind/smind/issues/105)) ([13245e1](https://github.com/spacingmind/smind/commit/13245e1172d2f319c3b633c37e0ec6051ff87d82))
* **taskrunner:** AllowlistedCommand handles cd-prefixed chained commands ([#103](https://github.com/spacingmind/smind/issues/103)) ([80c3b79](https://github.com/spacingmind/smind/commit/80c3b796e651066e41cb13c21ce969dd84000d08))
* **taskrunner:** auto-allow ACP file edits inside the worktree under auto-safe ([#111](https://github.com/spacingmind/smind/issues/111)) ([fb8a2a3](https://github.com/spacingmind/smind/commit/fb8a2a3e0b02604c1f988337bd6acb0a9978b934))
* **taskrunner:** claude runs with a human decider need acceptEdits mode ([#91](https://github.com/spacingmind/smind/issues/91)) ([f60a03d](https://github.com/spacingmind/smind/commit/f60a03d6fe32ad2cffb9a04263274f76529a0fa8))
* **taskrunner:** fall back to the ACP tool-call title for file-edit auto-allow ([#115](https://github.com/spacingmind/smind/issues/115)) ([d1da783](https://github.com/spacingmind/smind/commit/d1da783e1b12d0fa5b43528f72bd59dbb7df6fb0))
* **taskrunner:** pre-approve allowlisted Bash at the Claude CLI's own gate ([#107](https://github.com/spacingmind/smind/issues/107)) ([2bb1e57](https://github.com/spacingmind/smind/commit/2bb1e57e61436f4e6e3b3c600a875b3a97fe9800))
* **taskrunner:** resolve relative paths in ACP structured locations too ([#118](https://github.com/spacingmind/smind/issues/118)) ([5589b7a](https://github.com/spacingmind/smind/commit/5589b7a9b34c6d12d1985a3ca9dc6172cc68459a))
* **taskrunner:** resolve relative paths in ACP title-fallback file-edit gate ([#117](https://github.com/spacingmind/smind/issues/117)) ([24143e6](https://github.com/spacingmind/smind/commit/24143e6901a75ecf19c97bc1f7b935ed53c6512f))
* **terminal:** close checkpoint/finish write race and reap zombies on Create failure ([1a19ae7](https://github.com/spacingmind/smind/commit/1a19ae7856ae854c82ed2dc4e3d32fd486e3ecea))
* **ux:** stop leaking a raw stat error, tighten guide copy at 3 spots ([#74](https://github.com/spacingmind/smind/issues/74)) ([1a51f0a](https://github.com/spacingmind/smind/commit/1a51f0af1016e2072d4401270c026cabcf82ce0c))
* **web:** clip sidebar container overflow so long content can't bleed out ([#78](https://github.com/spacingmind/smind/issues/78)) ([2c65046](https://github.com/spacingmind/smind/commit/2c650467edc6dd5184b12e2e5c316a7e71820f49))
* **web:** close the remaining min-w-0 gap in the sidebar's own flex chain ([#76](https://github.com/spacingmind/smind/issues/76)) ([8f55cd1](https://github.com/spacingmind/smind/commit/8f55cd1a2bd8e56204f5774b61c45f8f67ab747e))
* **web:** handleClose must reset lastTerminalIdRef, not just terminalId ([0dc52fb](https://github.com/spacingmind/smind/commit/0dc52fb103d8a4cd93a836ea269a372f78d160ba))
* **web:** isolate one throwing onClose callback from its siblings ([8f21c1d](https://github.com/spacingmind/smind/commit/8f21c1d5b29f69927859af946154a5f6513545c7))
* **web:** long names no longer overflow/overlap in sidebar, tabs, and panes ([#75](https://github.com/spacingmind/smind/issues/75)) ([a98e1e2](https://github.com/spacingmind/smind/commit/a98e1e273fcfd9700587441239f57e4ebd996b31))
* **web:** reconnect must resolve previousId to its exact session ([b9f550e](https://github.com/spacingmind/smind/commit/b9f550e5111b67944f208614b01a77557d3b2c73))
* **workspace:** checkpoint task work before archiving ([#52](https://github.com/spacingmind/smind/issues/52)) ([06d6a87](https://github.com/spacingmind/smind/commit/06d6a87b98e94c8bc0f3698eed8ff5e31ac7958f))
* **workspace:** default empty workspace title to repo dir name; exclude archived tasks from task.list ([#84](https://github.com/spacingmind/smind/issues/84)) ([82b390e](https://github.com/spacingmind/smind/commit/82b390e34fa6dde8f1987f7e539fb483039cdf0f))
* **wsapi:** stop pumpEvents from spinning at 100% CPU after connection close ([#95](https://github.com/spacingmind/smind/issues/95)) ([f8d1bf7](https://github.com/spacingmind/smind/commit/f8d1bf7e16851e7f222a7ea72d6b12f0eb07feb7))

## [0.5.0](https://github.com/spacingmind/smind/compare/v0.4.0...v0.5.0) (2026-09-09)


### Features

* live UI on events, provider dropdown, per-file commit flow, conflict detection ([#65](https://github.com/spacingmind/smind/issues/65)) ([1154fcd](https://github.com/spacingmind/smind/commit/1154fcd656110f076b9625e493c8afb214b88569))

## [0.4.0](https://github.com/spacingmind/smind/compare/v0.3.0...v0.4.0) (2026-09-09)


### Features

* editor preview pane, tab registry with per-task tabs, wsapi event subscription, archive checkpoint ([#56](https://github.com/spacingmind/smind/issues/56)) ([f621492](https://github.com/spacingmind/smind/commit/f621492159de7956b247bb2b815e599180541707))

## [0.3.0](https://github.com/spacingmind/smind/compare/v0.2.0...v0.3.0) (2026-08-28)


### Features

* add Codex (OpenAI) as a native third-party provider ([#40](https://github.com/spacingmind/smind/issues/40)) ([9fcb01b](https://github.com/spacingmind/smind/commit/9fcb01b9bb9ec7ec9f890da02cbd451899869c59))
* add Kimi as a second ACP-speaking provider ([#39](https://github.com/spacingmind/smind/issues/39)) ([cc47ee7](https://github.com/spacingmind/smind/commit/cc47ee70feb77c14f46c543f9a4b0824c278fdf6))
* persist run/conversation history so it survives a daemon restart ([#38](https://github.com/spacingmind/smind/issues/38)) ([84f3ee5](https://github.com/spacingmind/smind/commit/84f3ee56f956412e7be1dc058a7d54645211912f))


### Bug Fixes

* close a race between Stop's cancellation and abandoning a pending permission request ([#41](https://github.com/spacingmind/smind/issues/41)) ([87f5acf](https://github.com/spacingmind/smind/commit/87f5acf3092ebe45932844801c64edbcd9053a93))
* kill in-flight run.start subprocesses on daemon shutdown ([#37](https://github.com/spacingmind/smind/issues/37)) ([f575359](https://github.com/spacingmind/smind/commit/f575359d26e6ddfb2af10c67d2209b975e4e7ed3))
* persist a run's terminal status before it becomes visible in memory ([#42](https://github.com/spacingmind/smind/issues/42)) ([5adb204](https://github.com/spacingmind/smind/commit/5adb204caf59191e3557d6f1b76fdb7b0af169c3))

## [0.2.0](https://github.com/spacingmind/smind/compare/v0.1.0...v0.2.0) (2026-08-28)


### Features

* add ACP client for spawning and driving GLM/other ACP agents ([b15b895](https://github.com/spacingmind/smind/commit/b15b895f5d74b4ce9eb32236daca7944dcb819ac))
* add Anthropic and OpenAI OAuth refresh implementations ([291b761](https://github.com/spacingmind/smind/commit/291b7619e79076078d1c49d7f58ca8ae8cc49fae))
* add CI workflow and npm name-reservation stub ([6e6ba3e](https://github.com/spacingmind/smind/commit/6e6ba3e10b035b5e02e1fef48fa5028eb6edf36a))
* add internal/accounts typed registry over internal/store ([a040854](https://github.com/spacingmind/smind/commit/a0408544b306f20d0cf17a9a83d64d50a8fbeb02))
* add internal/routing account-selection engine ([5b41c80](https://github.com/spacingmind/smind/commit/5b41c8072666cb11c6e365591b577c181442e970))
* add internal/taskrunner, unifying ACP/Claude Code task turns ([d720169](https://github.com/spacingmind/smind/commit/d7201699fd1d7f0be55685c70dd29123bd3a1d6e))
* add internal/workspace service layer with real git worktrees ([0ae79bc](https://github.com/spacingmind/smind/commit/0ae79bcac2246be9858a214dddafbd633fe5b9f1))
* add Kimi, xAI, and Antigravity OAuth refresh implementations ([5293b42](https://github.com/spacingmind/smind/commit/5293b429144f40e0af027664c57acf8759d229b3))
* add refs map, roadmap, and dev skills ([d38f12b](https://github.com/spacingmind/smind/commit/d38f12b8f9b8e4563fb50f2451111b4d1b6d38ac))
* add reverse proxy endpoints for Anthropic and OpenAI ([b99ba82](https://github.com/spacingmind/smind/commit/b99ba82eb18d4c2535a247eae6c69eb870e083a4))
* add simple bearer-token auth for the smind HTTP API ([1807b2a](https://github.com/spacingmind/smind/commit/1807b2ad29fa8367935302c3f779b21aa9ab1d61))
* add Space CRUD to workspace.Manager, expose RunPrompt's GLM command for testing ([b0e741c](https://github.com/spacingmind/smind/commit/b0e741c29eb7f32ac32e8592228a4c19d7e0b09d))
* add SQLite-backed store for accounts, routing decisions, quota snapshots ([7c71024](https://github.com/spacingmind/smind/commit/7c71024b3e47b3b476fe427e412270598853b139))
* add TTL-cached quota poller backed by store's quota_snapshots ([bc7b7ea](https://github.com/spacingmind/smind/commit/bc7b7ea8b2673588bc93bf2b992584ffecf4747a))
* add uTLS-based RoundTripper for outbound TLS fingerprinting ([5c6beae](https://github.com/spacingmind/smind/commit/5c6beaecfddc8c367779f7b196155c3f41916845))
* add WebSocket RPC API (internal/wsapi) for workspace/space/task CRUD and streaming task.prompt ([3ad2b35](https://github.com/spacingmind/smind/commit/3ad2b35e40f4e00cc8aeba05a84d3eb7e149170e))
* add Workspace/Space/Task data model to internal/store ([28a00c8](https://github.com/spacingmind/smind/commit/28a00c82e73024010779096d7add7e958354f532))
* run registry backend (internal/runs) + wsapi run.* methods ([#19](https://github.com/spacingmind/smind/issues/19)) ([6239064](https://github.com/spacingmind/smind/commit/6239064ff497613b1d9a3294c9227b15ffcebc02))


### Bug Fixes

* close/send race in acp.Client.Prompt ([e31b2ba](https://github.com/spacingmind/smind/commit/e31b2ba7a2ea72f82c7320edca4943d11a2e5003))
* close/send race in acp.Client.Prompt ([25450dd](https://github.com/spacingmind/smind/commit/25450dddc1647077f45eafd13e764baa0370aed2))
* guard final Done event send with ctx.Done() ([9d517a8](https://github.com/spacingmind/smind/commit/9d517a8de79c585e8c1deb40ece1018ce481bfd6))
* remove flaky timing assertion in streaming passthrough test ([bab67dc](https://github.com/spacingmind/smind/commit/bab67dcbf0d858a9d7d493f7046fe13e23004943))
* remove flaky timing assertion in TestProxy_StreamingPassthrough ([18d53c2](https://github.com/spacingmind/smind/commit/18d53c235b0452af5b810a9477c6b7cdb774bd41))
