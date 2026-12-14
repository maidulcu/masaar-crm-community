# Masaar help articles

These files are the help centre inside the app (**Help** in the menu, and the **?** button on
each page). They are also readable here on GitHub.

- One file per article: `<slug>.md` in English. An Arabic version goes in `<slug>.ar.md`.
- Front matter at the top of each file: `title`, `summary`, `section` (groups articles on the
  help page) and `order` (sorts them).
- Supported Markdown: `##` and `###` headings, paragraphs, `-` and `1.` lists (one level of
  indented bullets under an item), `>` notes, tables,
  code blocks, **bold**, *italic*, `code` and links. HTML is not supported.
- Link to other articles as `/help/<slug>` and to app pages by their path, for example
  `/settings/whatsapp`.
- Which article the **?** button opens is set in `web/lib/helpLinks.ts`.

Write for the person using the app: plain words, short steps, the names of buttons as they
appear on screen. Fixes are welcome as pull requests.
