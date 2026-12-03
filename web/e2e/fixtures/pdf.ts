/** Minimal valid two-page PDF for e2e fixtures (real xref, renderable by pdf.js). */
function esc(s: string): string {
  return s.replace(/\\/g, '\\\\').replace(/\(/g, '\\(').replace(/\)/g, '\\)')
}

export function twoPagePdf(): Uint8Array {
  const objs: string[] = []
  const add = (body: string): number => objs.push(body) + 0

  const catalog = add('') // 1
  const pagesObj = add('') // 2
  const font = add('<< /Type /Font /Subtype /Type1 /BaseFont /Helvetica >>') // 3

  const pageIds: number[] = []
  const linesPerPage = [
    ['J55 PDF preview', 'Page one of two', 'Zoom and page controls should work.'],
    ['J55 PDF preview', 'Page two of two', 'Second page renders in the sandboxed viewer.'],
  ]
  for (const lines of linesPerPage) {
    const [w, h] = [612, 792]
    let y = h - 72
    let stream = 'BT /F1 24 Tf\n'
    for (const line of lines) {
      stream += `1 0 0 1 72 ${y} Tm (${esc(line)}) Tj\n`
      y -= 36
    }
    stream += 'ET'
    const content = add(`<< /Length ${stream.length} >>\nstream\n${stream}\nendstream`)
    pageIds.push(
      add(
        `<< /Type /Page /Parent ${pagesObj} 0 R /MediaBox [0 0 ${w} ${h}] /Contents ${content} 0 R /Resources << /Font << /F1 ${font} 0 R >> >> >>`,
      ),
    )
  }

  objs[pagesObj - 1] = `<< /Type /Pages /Kids [${pageIds.map((id) => `${id} 0 R`).join(' ')}] /Count ${pageIds.length} >>`
  objs[catalog - 1] = `<< /Type /Catalog /Pages ${pagesObj} 0 R >>`

  let out = '%PDF-1.7\n%\u00e2\u00e3\u00cf\u00d3\n'
  const offsets: number[] = []
  objs.forEach((body, i) => {
    offsets.push(out.length)
    out += `${i + 1} 0 obj\n${body}\nendobj\n`
  })
  const xref = out.length
  out += `xref\n0 ${objs.length + 1}\n0000000000 65535 f \n`
  for (const off of offsets) out += `${String(off).padStart(10, '0')} 00000 n \n`
  out += `trailer\n<< /Size ${objs.length + 1} /Root ${catalog} 0 R >>\nstartxref\n${xref}\n%%EOF\n`
  return Uint8Array.from(out, (c) => c.charCodeAt(0))
}
