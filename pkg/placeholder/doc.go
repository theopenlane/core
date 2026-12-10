// Package placeholder fills {{name}}, {{name|default}} and date offset {{name+N}} variable placeholders in JSON
// documents, escaping each value so a filled document stays valid JSON, or unescaped in text documents, and renders
// {{#if name}} ... {{/if}} conditional blocks
package placeholder
