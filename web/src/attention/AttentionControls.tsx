import { Link } from 'react-router-dom'
import { notificationsSupported } from './alerts'
import { useAttention } from './AttentionContext'

// AttentionControls sits in the top bar: a count of tickets waiting on the
// human across all projects, and the switch for sound and notifications.
export function AttentionControls() {
  const { items, alertsOn, toggleAlerts } = useAttention()
  const count = items?.length ?? 0
  const blocked = alertsOn && notificationsSupported() && Notification.permission === 'denied'
  return (
    <div className="attention-controls">
      {count > 0 && (
        <Link to="/" className="attention-pill" title="Tickets waiting on you, across all projects">
          ● {count} need{count === 1 ? 's' : ''} you
        </Link>
      )}
      <button
        className={`btn btn-sm attention-toggle${alertsOn ? ' on' : ''}`}
        onClick={toggleAlerts}
        title={
          alertsOn
            ? blocked
              ? 'Sound is on. Desktop notifications are blocked in this browser’s site settings.'
              : 'Chime and desktop notification when an agent needs you. Click to turn off.'
            : 'Turn on a chime and desktop notification when an agent needs you'
        }
      >
        {alertsOn ? '🔔 Alerts on' : '🔕 Alerts off'}
      </button>
    </div>
  )
}
