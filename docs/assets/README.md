# Documentation assets

Workkeel uses original explanatory diagrams:

- `workkeel-workflow.svg` and `workkeel-workflow-mobile.svg`: the same lifecycle
  in wide and narrow layouts, including risk, exact-commit review and explicit
  approver rework.
- `workkeel-core-optional.svg`: repository files and CLI beside your coding tool,
  with the optional weekly report in a dashed box.
- `workkeel-architecture.svg` and `workkeel-architecture-mobile.svg`: four-layer
  diagrams kept from Workkeel 2.x. They still show native dispatch and model
  policy, which Workkeel 3.0.0 removed, so no current guide links them.
- `workkeel-flow.html`: self-contained, offline state animation of the task
  lifecycle (`intake` → `build` → `test` → `release_gate` → `done`); play, pause
  and step through native execution, review and handoff, rework or cancellation.
  English and Traditional Chinese labels are included. This is a simulation,
  not a monitor; it never reads task data, contacts a service or calls a model.

The five SVGs are committed files. Workkeel 2.x generated them with a Node
script that was removed with the rest of the Node source; until a replacement
exists, edit the SVG files directly and check both layouts after a change.

The HTML is its own editable source. Download it or open the cloned file directly
in a browser; no local server or install is needed. GitHub's file view shows its
source, not the interactive page. README uses static SVGs, so its essential
explanation remains visible without JavaScript or animation. Inspect desktop and
mobile layouts, light/dark appearance, keyboard controls and reduced motion.

The stacked-layer organization was inspired by a reader-supplied infographic;
no third-party artwork, icons, branding or diagram text is reproduced. These
assets are repository-authored and covered by the project's MIT license.
