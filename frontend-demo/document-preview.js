import { marked } from "./node_modules/marked/lib/marked.esm.js";
import DOMPurify from "./node_modules/dompurify/dist/purify.es.mjs";

let diagramRenderer;

export async function renderMarkdown(container, markdown) {
  container.replaceChildren(DOMPurify.sanitize(marked.parse(markdown), {
    USE_PROFILES: { html: true },
    RETURN_DOM_FRAGMENT: true,
    FORBID_TAGS: ["style", "form", "input", "button", "textarea", "select"],
    FORBID_ATTR: ["style", "id", "name", "target", "autofocus"],
  }));

  const blocks = container.querySelectorAll("pre > code.language-mermaid");
  if (!blocks.length) return;
  diagramRenderer ??= import("./node_modules/mermaid/dist/mermaid.esm.min.mjs").then(({ default: mermaid }) => {
    mermaid.initialize({ startOnLoad: false, securityLevel: "sandbox", suppressErrorRendering: true });
    return mermaid;
  });

  for (const block of blocks) {
    if (!block.isConnected) break;
    const source = block.parentElement;
    const diagram = document.createElement("div");
    diagram.className = "mermaid-diagram";
    diagram.textContent = block.textContent;
    source.before(diagram);
    try {
      const mermaid = await diagramRenderer;
      if (!diagram.isConnected) break;
      await mermaid.run({ nodes: [diagram] });
      const frame = diagram.querySelector("iframe");
      if (frame) frame.title = "Mermaid 图表";
      source.remove();
    } catch {
      diagram.remove();
      const notice = document.createElement("p");
      notice.textContent = "这张 Mermaid 图表无法渲染，以下为图表源码。";
      source.before(notice);
    }
  }
}
