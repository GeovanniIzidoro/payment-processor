import type { ReactNode } from 'react'

export function ConsolePageHeading({ eyebrow, title, description, action }: {
  eyebrow: string
  title: string
  description: string
  action?: ReactNode
}) {
  return (
    <div className="page-heading">
      <div>
        <div className="eyebrow"><span className="eyebrow-line" /> {eyebrow}</div>
        <h1>{title}<span className="heading-period">.</span></h1>
        <p>{description}</p>
      </div>
      {action}
    </div>
  )
}
