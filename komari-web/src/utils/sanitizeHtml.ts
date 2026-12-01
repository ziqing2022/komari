const ALLOWED_HTML_TAGS = new Set([
  "a",
  "abbr",
  "b",
  "blockquote",
  "br",
  "code",
  "dd",
  "del",
  "div",
  "dl",
  "dt",
  "em",
  "h1",
  "h2",
  "h3",
  "h4",
  "h5",
  "h6",
  "hr",
  "i",
  "img",
  "ins",
  "kbd",
  "li",
  "mark",
  "ol",
  "p",
  "pre",
  "q",
  "s",
  "small",
  "span",
  "strong",
  "sub",
  "sup",
  "table",
  "tbody",
  "td",
  "tfoot",
  "th",
  "thead",
  "tr",
  "u",
  "ul",
]);

const ALLOWED_HTML_ATTRS = new Set([
  "alt",
  "aria-hidden",
  "aria-label",
  "class",
  "colspan",
  "height",
  "href",
  "id",
  "rel",
  "rowspan",
  "src",
  "target",
  "title",
  "width",
]);

const ALLOWED_SVG_TAGS = new Set([
  "circle",
  "clippath",
  "defs",
  "desc",
  "ellipse",
  "g",
  "line",
  "lineargradient",
  "mask",
  "path",
  "polygon",
  "polyline",
  "radialgradient",
  "rect",
  "stop",
  "svg",
  "symbol",
  "title",
  "use",
]);

const isSafeUrl = (raw: string, allowRelative = true): boolean => {
  const cleaned = raw.replace(/[\u0000-\u0020]+/g, "").trim();
  if (!cleaned) return false;
  if (allowRelative && (cleaned.startsWith("#") || (cleaned.startsWith("/") && !cleaned.startsWith("//")))) {
    return true;
  }
  if (allowRelative && !/^[a-zA-Z][a-zA-Z0-9+.-]*:/.test(cleaned) && !cleaned.startsWith("//")) {
    return true;
  }
  try {
    const parsed = new URL(cleaned);
    return parsed.protocol === "http:" || parsed.protocol === "https:" || parsed.protocol === "mailto:" || parsed.protocol === "tel:";
  } catch {
    return false;
  }
};

export function sanitizeHtml(dirty: string): string {
  if (!dirty) return "";
  if (typeof DOMParser === "undefined") {
    return dirty.replace(/</g, "&lt;").replace(/>/g, "&gt;");
  }

  const doc = new DOMParser().parseFromString(dirty, "text/html");
  const sanitizeNode = (node: Node) => {
    for (const child of Array.from(node.childNodes)) {
      if (child.nodeType === Node.COMMENT_NODE) {
        child.remove();
        continue;
      }
      if (child.nodeType !== Node.ELEMENT_NODE) {
        continue;
      }
      const el = child as Element;
      const tag = el.tagName.toLowerCase();
      if (!ALLOWED_HTML_TAGS.has(tag)) {
        if (tag === "script" || tag === "style" || tag === "iframe" || tag === "object" || tag === "embed" || tag === "svg" || tag === "math" || tag === "template") {
          el.remove();
        } else {
          sanitizeNode(el);
          el.replaceWith(...Array.from(el.childNodes));
        }
        continue;
      }

      for (const attr of Array.from(el.attributes)) {
        const name = attr.name.toLowerCase();
        if (name.startsWith("on") || !ALLOWED_HTML_ATTRS.has(name)) {
          el.removeAttribute(attr.name);
          continue;
        }
        if (name === "href" || name === "src") {
          if (!isSafeUrl(attr.value)) {
            el.removeAttribute(attr.name);
          }
        }
        if (name === "target" && attr.value !== "_blank" && attr.value !== "_self") {
          el.removeAttribute(attr.name);
        }
      }

      if (tag === "a" && el.getAttribute("target") === "_blank") {
        const existingRel = (el.getAttribute("rel") || "").split(/\s+/).filter(Boolean);
        const relSet = new Set(existingRel);
        relSet.add("noopener");
        relSet.add("noreferrer");
        el.setAttribute("rel", Array.from(relSet).join(" "));
      }

      sanitizeNode(el);
    }
  };

  sanitizeNode(doc.body);
  return doc.body.innerHTML;
}

const hasUnsafeSvgValue = (value: string) =>
  /(?:javascript:|vbscript:|data:|url\(\s*(?!#)|expression\s*\()/i.test(value);

export function sanitizeSvg(source: string): string | null {
  if (!source || typeof DOMParser === "undefined") return null;
  const doc = new DOMParser().parseFromString(source, "image/svg+xml");
  const root = doc.documentElement;
  if (!root || root.localName?.toLowerCase() !== "svg" || doc.querySelector("parsererror")) {
    return null;
  }

  const walk = (parent: Element) => {
    for (const child of Array.from(parent.children)) {
      const tagName = child.localName?.toLowerCase();
      if (!tagName || !ALLOWED_SVG_TAGS.has(tagName)) {
        child.remove();
        continue;
      }
      walk(child);
    }
    for (const attr of Array.from(parent.attributes)) {
      const name = attr.name.toLowerCase();
      const value = attr.value.trim();
      if (name.startsWith("on") || name === "src" || name === "style") {
        parent.removeAttribute(attr.name);
        continue;
      }
      if (name === "href" || name === "xlink:href") {
        if (!/^#[a-zA-Z_][\w-]*$/.test(value)) {
          parent.removeAttribute(attr.name);
        }
        continue;
      }
      if (hasUnsafeSvgValue(value)) {
        parent.removeAttribute(attr.name);
      }
    }
  };

  walk(root);
  root.setAttribute("width", "100%");
  root.setAttribute("height", "100%");
  root.style.display = "block";
  root.style.width = "100%";
  root.style.height = "100%";
  return root.outerHTML;
}

export function encodeSafePathSegments(rawPath: string): string | null {
  const trimmed = rawPath.trim();
  if (!trimmed || trimmed.startsWith("/") || trimmed.includes("\\") || trimmed.includes("?") || trimmed.includes("#")) {
    return null;
  }
  const parts = trimmed.split("/").filter(Boolean);
  if (parts.length === 0) return null;
  for (const part of parts) {
    if (part === "." || part === ".." || part.includes("\0")) {
      return null;
    }
  }
  return parts.map((segment) => encodeURIComponent(segment)).join("/");
}

export function sanitizeCssIdentifier(raw: string): string {
  return raw.replace(/[^a-zA-Z0-9_-]/g, "");
}

export function sanitizeCssColor(raw: string): string | null {
  const trimmed = raw.trim();
  if (!trimmed || /[;{}<>\\]|url\s*\(|expression\s*\(/i.test(trimmed)) {
    return null;
  }
  return trimmed;
}
