# Interface icons

Small controls the brand sheet doesn't have (the sheet's own icons, generated into `assets/icons/`, come first). Drawn by
hand for Beluga in the sheet's marker style: one 2.3-unit round-capped line on a 24-unit grid, slightly uneven curves.

Only `<path d="…"/>` elements, stroked in `currentColor`: the desktop inlines them, and the Android app reads the same
paths (`ui/Icons.kt`). `settings` is a ship's wheel, `send` a paper plane.
