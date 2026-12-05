## LAN Readiness Benchmark (Localhost Server — N=350, Rooms=10)

> Catatan: Pengukuran ini adalah **benchmark server localhost** (bukan gladi Wi-Fi fisik multi-perangkat). Autosave per butir tidak disimulasikan karena belum menjadi fitur produksi.

- **Timestamp UTC**: 2026-12-05T01:51:25Z
- **ACKed final submissions**: 350 / 350
- **Identical retry verified**: 35
- **Conflicting overwrite rejected (409)**: 18
- **Post-SIGKILL restart + drain**: restart+drain=256ms, drain=154ms (pending=0 processing=0 failed=0 done=350)
- **Peak SQLite WAL size**: 6.16 MB
- **Per-attempt reconciliation**: lost_acked=0, duplicate_rows=0, receipt_or_hash_mismatch=0, score_or_source_mismatch=0, failed_intake=0

| Endpoint | Count | Errors | P50 | P95 | P99 | Max |
|---|---:|---:|---:|---:|---:|---:|
| `student_login` | 350 | 0 | 114ms | 176ms | 208ms | 238ms |
| `student_start` | 350 | 0 | 108ms | 315ms | 763ms | 1.138s |
| `content_html` | 350 | 0 | 54ms | 126ms | 154ms | 173ms |
| `media_range_206` | 350 | 0 | 54ms | 128ms | 149ms | 175ms |
| `supervisor_cockpit` | 30 | 0 | 2ms | 67ms | 86ms | 87ms |
| `student_poll` | 350 | 0 | 53ms | 70ms | 75ms | 87ms |
| `reconnect_resume` | 105 | 0 | 40ms | 73ms | 81ms | 83ms |
| `final_submit` | 350 | 0 | 77ms | 104ms | 106ms | 121ms |
| `idempotent_retry` | 35 | 0 | 36ms | 58ms | 59ms | 59ms |
| `conflict_overwrite_409` | 18 | 0 | 30ms | 58ms | 58ms | 58ms |

## LAN Readiness Benchmark (Localhost Server — N=500, Rooms=15)

> Catatan: Pengukuran ini adalah **benchmark server localhost** (bukan gladi Wi-Fi fisik multi-perangkat). Autosave per butir tidak disimulasikan karena belum menjadi fitur produksi.

- **Timestamp UTC**: 2026-12-05T01:51:39Z
- **ACKed final submissions**: 500 / 500
- **Identical retry verified**: 50
- **Conflicting overwrite rejected (409)**: 25
- **Post-SIGKILL restart + drain**: restart+drain=409ms, drain=307ms (pending=0 processing=0 failed=0 done=500)
- **Peak SQLite WAL size**: 5.05 MB
- **Per-attempt reconciliation**: lost_acked=0, duplicate_rows=0, receipt_or_hash_mismatch=0, score_or_source_mismatch=0, failed_intake=0

| Endpoint | Count | Errors | P50 | P95 | P99 | Max |
|---|---:|---:|---:|---:|---:|---:|
| `student_login` | 500 | 0 | 118ms | 176ms | 213ms | 237ms |
| `student_start` | 500 | 0 | 111ms | 329ms | 702ms | 1.015s |
| `content_html` | 500 | 0 | 51ms | 136ms | 165ms | 247ms |
| `media_range_206` | 500 | 0 | 45ms | 131ms | 169ms | 189ms |
| `supervisor_cockpit` | 45 | 0 | 2ms | 136ms | 148ms | 153ms |
| `student_poll` | 500 | 0 | 102ms | 117ms | 136ms | 151ms |
| `reconnect_resume` | 150 | 0 | 49ms | 86ms | 110ms | 129ms |
| `final_submit` | 500 | 0 | 93ms | 134ms | 136ms | 141ms |
| `idempotent_retry` | 50 | 0 | 44ms | 80ms | 82ms | 85ms |
| `conflict_overwrite_409` | 25 | 0 | 69ms | 85ms | 87ms | 88ms |

## LAN Readiness Benchmark (Localhost Server — N=1000, Rooms=29)

> Catatan: Pengukuran ini adalah **benchmark server localhost** (bukan gladi Wi-Fi fisik multi-perangkat). Autosave per butir tidak disimulasikan karena belum menjadi fitur produksi.

- **Timestamp UTC**: 2026-12-05T01:51:55Z
- **ACKed final submissions**: 1000 / 1000
- **Identical retry verified**: 100
- **Conflicting overwrite rejected (409)**: 50
- **Post-SIGKILL restart + drain**: restart+drain=712ms, drain=611ms (pending=0 processing=0 failed=0 done=1000)
- **Peak SQLite WAL size**: 6.67 MB
- **Per-attempt reconciliation**: lost_acked=0, duplicate_rows=0, receipt_or_hash_mismatch=0, score_or_source_mismatch=0, failed_intake=0

| Endpoint | Count | Errors | P50 | P95 | P99 | Max |
|---|---:|---:|---:|---:|---:|---:|
| `student_login` | 1000 | 0 | 117ms | 175ms | 208ms | 321ms |
| `student_start` | 1000 | 0 | 132ms | 416ms | 987ms | 2.174s |
| `content_html` | 1000 | 0 | 76ms | 148ms | 170ms | 212ms |
| `media_range_206` | 1000 | 0 | 72ms | 140ms | 178ms | 214ms |
| `supervisor_cockpit` | 87 | 0 | 3ms | 223ms | 245ms | 256ms |
| `student_poll` | 1000 | 0 | 198ms | 240ms | 264ms | 317ms |
| `reconnect_resume` | 300 | 0 | 97ms | 159ms | 184ms | 228ms |
| `final_submit` | 1000 | 0 | 244ms | 343ms | 351ms | 355ms |
| `idempotent_retry` | 100 | 0 | 105ms | 195ms | 205ms | 208ms |
| `conflict_overwrite_409` | 50 | 0 | 149ms | 206ms | 216ms | 227ms |

