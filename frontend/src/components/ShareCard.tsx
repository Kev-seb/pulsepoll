import { useState } from 'react'
import { Link } from 'react-router'
import { QRCodeSVG } from 'qrcode.react'

export function ShareCard({ pollId }: { pollId: string }) {
  const url = `${window.location.origin}/p/${pollId}`
  const [copied, setCopied] = useState(false)

  const copy = async () => {
    try {
      await navigator.clipboard.writeText(url)
    } catch {
      // Clipboard API blocked (e.g. insecure context); select-and-copy fallback.
      const input = document.getElementById('share-url') as HTMLInputElement | null
      input?.select()
      document.execCommand('copy')
    }
    setCopied(true)
    window.setTimeout(() => setCopied(false), 1800)
  }

  return (
    <section className="card share">
      <h3>Share this poll</h3>
      <p className="muted small">Anyone with the link can vote — no account needed.</p>
      <div className="copy-row">
        <input id="share-url" readOnly value={url} onFocus={(e) => e.currentTarget.select()} aria-label="Poll link" />
        <button className="btn btn-primary btn-sm" onClick={copy}>
          {copied ? 'Copied!' : 'Copy'}
        </button>
      </div>
      <div className="qr">
        <QRCodeSVG value={url} size={148} marginSize={2} />
      </div>
      <Link to={`/p/${pollId}/present`} className="btn btn-secondary btn-block">
        Open presenter view ↗
      </Link>
    </section>
  )
}
