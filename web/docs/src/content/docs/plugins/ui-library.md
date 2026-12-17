---
title: UI library
description: The @aphel/ui components and design tokens that plugin screens should use, and how plugin CSS interacts with them.
sidebar:
  order: 53
---

`@aphel/ui` is the component library of Aphel. The host provides it to plugins through the import map, and `@aphel/web-sdk` re-exports everything in it, so both imports give the same components:

```tsx
import { Button, Card, CardContent, Page, PageHeader } from '@aphel/ui'
```

Prefer `@aphel/ui` for components and `@aphel/web-sdk` for the rest of the platform (hooks, records, module registration); this keeps a screen's imports easy to read.

## Choosing components

Build screens only from this library: no raw `button`, `input`, `select`, `textarea` or `table` elements, no hand-made spinners. When there is more than one option, use:

| Need | Use | Not for new code |
| --- | --- | --- |
| Choose one value | `NativeSelect`, or `SelectField` with an options array | `Select` |
| Error message | `Alert` | |
| Neutral information | `Notice` | `Alert` with other colors |
| Tabs | `UrlTabs` or `TabsNav` (the tab stays in the URL) | `Tabs`, unless the tab cannot live in the URL |
| Screen title | `PageHeader` | `PageTitle` on app screens |
| Confirmation | `ConfirmDialog` | |
| Loading | `Spinner`, `PageLoader`, `Skeleton` | an icon with `animate-spin` |

Components marked "not for new code" keep working and stay exported.

The components do not depend on i18n, the session or the API. Their colors, radii, heights and shadows come from design tokens (CSS custom properties), so a plugin screen built with them follows the chosen [interface plugin](/_aphel/docs/plugins/ui-plugins/) and the organization brand color automatically.

## Components

### Layout and structure

| Export | Notes |
| --- | --- |
| `Page`, `PageSection` | Page container. `Page` takes `width`: `'full'` (default), `'form'` or `'narrow'`, plus section props. |
| `PageHeader` | Props: `title`, `description?`, `actions?`, `back?: { to, label? }`, `badges?`, `icon?`, `level?: 'page' \| 'section'`, `className?`. Below 768px the page description is hidden and `actions` share the title line; `overflow?: { key, icon, label, onClick?, to?, disabled? }[]` lists secondary actions, shown as outline buttons on wide screens and in a **Mais ações** menu on phones. |
| `PageAction` | A header action: props `icon`, `label`, `onClick?` or `to?`, `variant?`, `disabled?`. A button with icon and text on wide screens, an icon button with the label for screen readers on phones. |
| `FilterBar` | The filter row of a screen: props `search?: { value, onValueChange, placeholder?, label?, clearLabel? }`, `shortcuts?: { key, label, count?, active, onSelect }[]`, `filters?: { key, label, control, active?, showLabel? }[]`, `actions?`. On wide screens one row with the search, the shortcuts as a segmented control and the controls. On phones the search and a **Filtros** button (with the number of active filters) that opens the controls in a bottom sheet, plus one scrollable line of shortcut chips. |
| `ShortcutChips` | One horizontally scrolling line of chips: props `items: { key, label, count?, active, onSelect }[]`, `label?`. |
| `PageTitle`, `SectionTitle` | Heading elements with the standard styles. |
| `Card`, `CardHeader`, `CardTitle`, `CardDescription`, `CardContent`, `CardFooter` | Card parts. |
| `Separator`, `Skeleton`, `Spinner` | |
| `SectionWorkspace`, `SectionIndex`, `SectionLink`, `SectionContent` | A list of links next to the content of the active one. `SectionWorkspace` takes `value`, `defaultValue`, `onValueChange`. |
| `UrlTabs` | Tabs stored in the URL. Props: `tabs: { key, label, content }[]`, `param` (default `'tab'`). |
| `Tabs`, `TabsList`, `TabsTrigger`, `TabsContent`, `TabsNav`, `TabsNavItem` | Radix tabs and a router based variant. |
| `MasterDetail` | Props: `items: { id, label, actions? }[]`, `selected`, `onSelect`, `header?`, `detail`. |
| `ItemList`, `ItemRow` | A simple bordered list. |
| `Dialog movable` | A window that can be dragged and does not block the page behind it; on phones it is a normal dialog. |
| `ResizeHandle` | The bar between two columns that changes the width of the first one. |
| `ReviewCard`, `ReviewReason`, `ReviewChoice`, `ReviewActions`, `ReviewListSkeleton` | One item waiting for a decision: kind, title, details, why, choice and buttons, and its loading state. |
| `ExpandableText` | A long text cut at 5 lines with **Ver tudo**; it can fetch the whole text when opened and hide the earlier messages of an email. |
| `CollectionView` | Searchable and filterable list. Props: `items`, `emptyTitle`, `searchLabel?`, `getSearchText?`, `filterLabel?`, `allLabel?`, `filters?`, `getFilterValue?`, `children(items)`. |
| `InfiniteCollection` | List that grows as the person scrolls, for items already in memory, with an "x of y" count. Props: `items`, `emptyTitle`, `step?` (default 50), `resetKey?` (start over when filters change), `scroll?` (wide items, such as a `bare` table, scroll sideways inside a `HorizontalScroll` while the page scrolls down as usual), `children(items)`. |
| `HorizontalScroll` | Bordered area whose content scrolls sideways while the page scrolls down; its scroll bar stays pinned to the bottom of the screen while the area is in view, so wide tables can be moved without reaching their end. Prop `barClassName?`. |
| `LoadMore` | End of a growing list: calls `onLoadMore` when it scrolls into view (`auto`, default on) and shows a button for keyboards. Props: `hasMore`, `onLoadMore`, `loading?`, `root?` (ref of the scrolling container to watch instead of the window). Pair it with `useInfiniteQuery` for server pages. |
| `useIncrementalItems` | Hook behind `InfiniteCollection`: `useIncrementalItems(items, { step?, resetKey? })` returns `{ visible, hasMore, showMore, total }`. |
| `AreaNavigation`, `SidebarLink`, `WorkspaceOptions` | Navigation helpers used by settings screens. `WorkspaceOptions` (`label`, `count?`, `compact?`) opens its content in a bottom sheet on phones and a side panel on wide screens; `compact` makes the trigger an icon button on phones. |

### Forms and inputs

| Export | Notes |
| --- | --- |
| `Button` | `variant`: `default`, `destructive`, `outline`, `secondary`, `ghost`, `link`. `size`: `default`, `sm`, `lg`, `icon`, `icon-sm` (28 px) and `icon-xs` (20 px, for the remove button inside a chip or tag). `asChild` renders the child element (for links). |
| `Input`, `Textarea`, `Label`, `Checkbox`, `Switch` | Native element wrappers. |
| `Field` | Label, description and error around a control. Props: `label`, `id?`, `description?`, `error?`, `required?`, `hideLabel?`, `labelAction?`, `inline?`, `className?`, `children` (nodes or a function receiving `{ id, 'aria-describedby', 'aria-invalid' }`). |
| `FieldError` | Error text. |
| `SelectField` | Native select. Props: `value`, `onValueChange`, `options: { value, label }[]`, `emptyLabel?`, `allowEmpty?`. |
| `Select`, `SelectTrigger`, `SelectValue`, `SelectContent`, `SelectItem`, `SelectGroup`, `SelectLabel`, `SelectSeparator` | Radix select. Not for new code: use `NativeSelect`, `SelectField` or `Combobox`. |
| `Combobox` | Searchable choice in a popover, single or multiple. Props: `options: { value, label, content?, disabled? }[]`, `selected: string[]`, `onSelect(value)`, `search`, `onSearchChange`, `open`, `onOpenChange`, `children` (what the closed control shows), `trigger?` (your own button instead of the field-like control, e.g. "Add product"), `searchPlaceholder?`, `emptyMessage?`, `listLabel?`, `align?`, `contentClassName?`, `multiple?` (keeps the list open), `group` on options with `groupLabel?(group)` for headed sections, `checkmarks?` (false hides the selection column), `loading?`, `errorMessage?`, `disabled?`, `invalid?`. Filtering is yours: pass the options that match `search`, local or from the API. |
| `CheckboxList` | A list of options with checkboxes. Props: `options: { value, label, description?, depth?, disabled? }[]` (`depth` indents, for hierarchies), `value: string[]`, `onValueChange`, `legend?`, `description?`, `empty?`, `bordered?`, `disabled?`. |
| `RadioGroup` | One choice among a few options shown at once. Props: `options: { value, label, description?, disabled? }[]`, `value`, `onValueChange`, `legend?`, `description?`, `orientation?: 'vertical' \| 'horizontal'`, `name?`, `required?`, `invalid?`. |
| `Slider` | A range input. Props: `value`, `onValueChange`, `min?`, `max?`, `step?`, plus input props such as `aria-label`. |
| `FileDrop` | Drop zone with a button to choose files. Props: `onFiles(files)`, `onReject?(rejections)` (each with `reason: 'too-large' \| 'wrong-type'` and a ready message), `accept?`, `multiple?`, `maxSize?` (bytes), `busy?`, `disabled?`, `compact?`, `hint?`, `icon?`, `chooseLabel?`, `id?`, `children?` (replaces the prompt). |
| `FileButton` | Button that opens the file picker, with the same checks and `onFiles`/`onReject`/`accept`/`multiple`/`maxSize` props as `FileDrop`, plus every `Button` prop and `busy?`. Use it when the screen has no room for a drop zone. |
| `Board`, `BoardColumn`, `BoardCard` | Kanban board: columns you drop cards into, with screen reader announcements and arrow keys that jump one column. `Board`: `onMove(itemId, columnId, data)`, `renderOverlay?(itemId, data)` (the card under the pointer), `label?`, `busy?`. `BoardColumn`: `id`, `title`, `heading?`, `count?`, `countLabel?`, `accent?` (class) or `accentColor?`, `summary?` (under the title), `footer?` (e.g. load more), `compact?`. `BoardCard`: `id`, `label`, `data?` (handed back on move), `disabled?`. Loading the data is yours. `useBoardSensors()` gives the same mouse, touch and keyboard sensors. |
| `useRichEditor`, `RichToolbar`, `RichEditorFrame`, `RichEditorContent` | Rich text editing on one base. `useRichEditor({ label, id?, placeholder?, invalid?, describedBy?, features?, extensions?, contentClassName?, content, editable?, onUpdate?, … })` turns on what `features` asks for (`headings`, `underline`, `strike`, `code`, `codeBlock`, `horizontalRule`; links always) and sets the accessible attributes. `RichToolbar({ editor, actions, links?, allowRelativeLinks?, disabled?, children? })` shows the chosen actions (`bold`, `italic`, `underline`, `strike`, `heading2`, `heading3`, `bulletList`, `orderedList`, `blockquote`, `code`, `undo`, `redo`) and the link editor. Custom nodes use `RichNode`, `RichNodeView`, `richNodeView` and `mergeRichAttributes`; `parseRichHtml(html, features, extensions)` reads HTML into a document without a screen. |
| `SortableZones`, `SortableZone`, `useSortableZone`, `useSortableItem` | Several ordered lists that items move within and between (a palette and the columns of a form, for instance). `SortableZones({ onMove(itemId, overId), itemLabel, targetLabel, announcements?, instructions? })` wraps them; `SortableZone({ id, items })` is one list and `useSortableZone(id)` gives its drop `ref` and `isOver`; `useSortableItem(id)` gives the item `ref`, `style`, `isDragging`, `handleRef` and `handleProps`. `overId` is an item or a zone. |
| `TokenPicker` | Button that opens a searchable list of tokens to insert (template variables, placeholders). Props: `items: { key, label, group?, detail? }[]` (`detail` is shown on the right, defaults to `key`; items of one group must be next to each other), `onPick(key)`, `label` (button text), `searchPlaceholder?`, `emptyMessage?`, `errorMessage?`, `loading?`, `disabled?`, `groupLabel?(group)`, `align?`. |
| `SortableList` | A list reordered by dragging a handle or with the keyboard, with screen reader announcements. Props: `items`, `getId`, `getLabel`, `onReorder(ids, from, to)`, `renderItem(item, handle, index)` (place `handle` in the row), `disabled?`, `label?`, `layout?: 'list' | 'grid'` (grid: items of any size; arrow keys move one place in reading order), `itemClassName?` (string or per-item function, e.g. grid column spans), `draggingClassName?`, `handleClassName?`. `moveItem(items, from, to)` moves an entry. |
| `SearchInput` | Props: `value`, `onValueChange`, `wrapperClassName?`, `clearLabel?`. |
| `ToggleField` | Checkbox or switch with label. Props: `label`, `checked`, `onCheckedChange`, `type?: 'checkbox' \| 'switch'`, `description?`, `error?`, `disabled?`. |
| `OptionGroup` | Single (`value`, `onValueChange`, `clearable?`) or multiple (`multiple`, `value: string[]`) choice. `options: { value, label, icon?, disabled? }[]`. |
| `SegmentedControl` | Props: `value`, `onValueChange`, `options: { value, label, icon?, disabled?, ariaLabel? }[]`, `size?`, `mobile?: 'select' \| 'chips'` (on phones, a full-width select by default or one line of chips). |
| `OptionCard` | A selectable card. |
| `MoneyInput` | Props: `value` (string), `onValueChange`, `separators: { decimal, group }`, `decimals?`, `allowNegative?`. Get separators with `moneySeparatorsFromSetting`. |
| `NumberMaskInput` | Props: `kind`, `value`, `onValueChange`, `decimalSeparator?`. |
| `DialogForm` | Form with title, submit and cancel. Props: `title`, `submitLabel`, `cancelLabel`, `onCancel`, `onSubmit` (form), `description?`, `error?`, `pending?`, `submitDisabled?`, `submitVariant?`, `presentation?: 'dialog' \| 'page'`, `back?`. |

### Overlays and feedback

| Export | Notes |
| --- | --- |
| `Dialog`, `DialogTrigger`, `DialogContent`, `DialogHeader`, `DialogTitle`, `DialogDescription`, `DialogFooter`, `DialogClose`, `DialogPortal`, `DialogOverlay` | `DialogContent` takes `size` (`sm` to `3xl`), `side` (`center`, `left`, `right`, `bottom`) and `showCloseButton`. |
| `ConfirmDialog` | Props: `open`, `onOpenChange`, `title`, `onConfirm`, `description?`, `children?`, `confirmLabel?`, `cancelLabel?`, `variant?: 'default' \| 'destructive'`, `confirmationText?` (the user must type it), `confirmDisabled?`, `pending?`, `onError?`. |
| `Popover`, `PopoverTrigger`, `PopoverContent`, `PopoverAnchor`, `PopoverClose` | |
| `DropdownMenu` and its parts (`Item`, `CheckboxItem`, `RadioGroup`, `RadioItem`, `Label`, `Separator`, `Group`, `Content`, `Trigger`, `Portal`) | |
| `Tooltip`, `TooltipTrigger`, `TooltipContent`, `TooltipProvider` | The host already provides a `TooltipProvider`. |
| `toast(input)` | `{ title, description?, variant?: 'default' \| 'success' \| 'destructive', duration?, action?: { label, onClick, altText? } }`. The host mounts the `Toaster`, so do not mount another one. |
| `Alert` | An inline error box (`role="alert"`). |
| `EmptyState` | Props: `title?`, `description?`, `icon?`, `action?`. |
| `ErrorState` | Props: `title?`, `description?`, `onRetry?`. |
| `PageLoader` | Props: `label?`, `fullScreen?`. |
| `QueryState` | Renders loading, error and empty states for a query. Props: `query`, `children(data)`, `empty?`, `isEmpty?`, `skeletonClassName?`. |

### Data display

| Export | Notes |
| --- | --- |
| `Badge` | `variant`: `default`, `secondary`, `destructive`, `success`, `warning`, `outline`; or `tone`: `neutral`, `primary`, `success`, `warning`, `destructive`. Also `size` (`sm`, `md`), `count`, `icon`. |
| `StatusBadge` | A badge that requires `tone`; adds `struck`. |
| `Avatar` | Props: `name`, `size?: 'sm' \| 'md' \| 'lg' \| 'xl'`. |
| `Table`, `TableHeader`, `TableBody`, `TableFooter`, `TableRow`, `TableHead`, `TableCell`, `TableCaption` | `Table` draws its own bordered, scrolling container; `bare` gives only the `table` element, for a screen that already has one. `TableHeader sticky` keeps the header row on top while the rows scroll inside a container with its own height. |
| `UnstyledButton` | A button with no look of its own (only `type="button"`, the focus ring and the disabled state), for clickable rows, tiles, swatches and calendar cells that bring their own classes. Prefer `Button` or `ItemButton` when they fit. |
| `InlineInput`, `InlineTextarea` | Borderless text input and text area that take the look of the surrounding text, such as a title typed in place. |
| `Pagination`, `PaginationSummary`, `PageSizeSelect` | `Pagination` props: `page`, `perPage`, `total`, `onPageChange`. |
| `Chart` | Bar, line or pie chart with the theme's colors, tooltip and legend. Props: `kind: 'bar' \| 'line' \| 'pie'`, `data`, `categoryKey`, `series: { key, label, tone?, faded?, dashed?, showValues? }[]`, `label` (read by screen readers), `layout?: 'columns' \| 'rows'` (rows: horizontal bars), `height?`, `legend?`, `categoryWidth?`, `formatValue?`, `formatAxis?`, `renderTooltip?(datum)` (tooltip content for one category), `integer?` (whole-number axis), `hideValueAxis?`. `tone` is `primary`, `muted`, `success`, `warning`, `destructive` or a palette index; without it series take the palette (`--chart-1` to `--chart-8`) in order. |

### Utilities and labels

| Export | Notes |
| --- | --- |
| `cn(...)` | Class name merge (clsx and tailwind-merge). |
| `UiLabelsProvider`, `useUiLabels`, `defaultUiLabels`, `UiLabels` | The strings used inside components (close, retry, confirm, pagination, loading and so on). Inside the application the host already provides them in the user's language. Outside of it, wrap your tree in `UiLabelsProvider labels={{ ... }}`. The defaults are in Portuguese. |
| `parseDecimalSeparator`, `DECIMAL_SEPARATOR_CHARS`, `moneySeparatorsFromSetting` | Number parsing helpers. |

### Screen tops on phones

Below 768px the top of a screen has at most three lines before the content: the title with its actions as icons, the search with a **Filtros** button, and an optional line of shortcut chips. Everything else (secondary filters, sorting, display options, list actions) goes into a bottom sheet. Build screens with `PageHeader`, `PageAction` and `FilterBar` to get this layout.

## Tokens

The tokens are CSS custom properties defined on `:root`. Use them with `var(--name)` in CSS, or through Tailwind utilities when you import `@aphel/ui/theme.css` (for example `bg-card`, `text-muted-foreground`, `border-border`, `rounded-lg`). The complete list with default values for the light and dark themes is in [Design tokens](/_aphel/docs/reference/design-tokens/). The groups:

| Group | Tokens |
| --- | --- |
| Colors | `background`, `foreground`, `card`, `card-foreground`, `popover`, `popover-foreground`, `primary`, `primary-solid`, `primary-foreground`, `secondary`, `secondary-foreground`, `muted`, `muted-foreground`, `accent`, `accent-foreground`, `destructive`, `destructive-solid`, `destructive-foreground`, `success`, `success-solid`, `success-foreground`, `warning`, `warning-solid`, `warning-foreground`, `border`, `input`, `ring`, `sidebar`, `sidebar-foreground`, `sidebar-accent`, `sidebar-accent-foreground`, `sidebar-border` |
| Shape | `radius`, `button-radius`, `input-radius`, `checkbox-radius`, `badge-radius`, `card-radius`, `card-border-width`, `dialog-radius`, `popover-radius` |
| Size | `control-height-sm`, `control-height-md`, `control-height-lg` |
| Depth | `elevation-xs`, `elevation-sm`, `elevation-md`, `elevation-lg`, `overlay`, `card-shadow`, `popover-shadow` |
| Type | `font-family-sans`, `font-family-heading`, `font-family-mono` |
| Motion | `duration-fast` |

Two tokens of each pair matter for contrast: `primary` is a text and outline color that works on the page background, while `primary-solid` is a fill color that works behind `primary-foreground`. The same applies to `destructive`, `success` and `warning`.

## How plugin CSS interacts with the tokens

- Read tokens, do not redefine them. Only an [interface plugin](/_aphel/docs/plugins/ui-plugins/) should change token values, and it does so through `[ui.tokens]`, not through CSS in a bundle.
- Reference tokens as `var(--card)`, never as copies of their values.
- The page layer order is `theme, base, components, plugin-ui, utilities`. The `@aphel/ui` utilities used by a public app are placed in `plugin-ui`, below `utilities`. Follow the rules in [Web bundle](/_aphel/docs/plugins/web-bundle/) for prefixes and preflight.

### Organization brand color

An administrator can set a brand color for the organization. The application then sets these properties on the root element, which override the defaults of `primary`, `primary-solid` and `primary-foreground`:

| Property | Used for |
| --- | --- |
| `--org-primary` | `primary` in the light theme. |
| `--org-primary-dark` | `primary` in the dark theme. |
| `--org-primary-solid` | `primary-solid`. |
| `--org-primary-foreground` | `primary-foreground`. |

The defaults and the values generated by interface plugins are written as `var(--org-primary, <value>)`, so the brand color wins when it is set and your value applies when it is not. Do not set the `--org-*` properties yourself and do not hardcode brand colors in a plugin: use `primary` and `primary-solid`.

## Dark mode

The application currently runs only in the light theme: the root element always gets `data-theme="light"` and there is no user switch. The dark values of the tokens and the `[data-theme='dark']` rules exist, and `@aphel/ui/theme.css` defines the `dark:` variant (`dark:bg-card`) for when a dark theme is enabled. Build with tokens, and your screens will follow when that happens. Do not rely on dark mode being visible today.

## Using the library outside the application

Static [public web apps](/_aphel/docs/plugins/public-web-apps/) run outside the application shell. The host serves a prebuilt stylesheet for the library at `/shared/ui.css`, which contains the base reset, the tokens and the utilities of the components, and the module at `/shared/ui.js`. A page that imports them needs its own bundle and `UiLabelsProvider`, and must also load the interface stylesheet to follow the interface plugin.

## Related pages

- [Design tokens](/_aphel/docs/reference/design-tokens/)
- [UI plugins](/_aphel/docs/plugins/ui-plugins/)
- [Web bundle](/_aphel/docs/plugins/web-bundle/)
