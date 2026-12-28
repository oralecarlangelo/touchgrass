# Touchgrass storage and local deployment plan

Keep builds on their current hosts. Use the existing Operations → Storage screen and fleet authorization. Operators should see current pressure, the trend and safe next actions before opening technical details.

1. Extend the existing storage response with independent host history, a forecast and backup counts. Never report missing measurements as zero. Preserve the last usable data when Docker collection fails.
2. Attribute container and volume sizes to known projects. Show the shared cache budget separately. Exclude release tags, rollback references and shared objects from cleanup suggestions. Audit the existing confirmed prune.
3. Add opt-in, verified SQLite compression. Preserve the three newest raw copies, avoid unsafe inputs and track older archives without removing them. Test interrupted operations. Keep the existing external timer until a coordinated handoff.
4. Gate new Touchgrass deployment scripts on local capacity with an opt-in host guard. Serialize those builds, allow emergency rollback and test contention, stale telemetry and low resources. Keep external runner checks active.
5. Render the overview as labeled charts with icons, short status text and expandable details. Exercise full, empty, stale, partial and narrow-screen states. Preserve the bucket manager and image actions.
6. Run focused tests, Go race and lint checks, UI tests, production builds and local browser checks. Ship through develop with a documented rollout and rollback. No automatic pruning or change to live payments.
