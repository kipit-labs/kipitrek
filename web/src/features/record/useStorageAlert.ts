import { useEffect } from 'react'
import { useTranslation } from 'react-i18next'
import { toast } from 'sonner'

import { useRecord } from './store'

/** Says on any page, until it is over, that the recording can't be kept; the record page says it itself. */
export function useStorageAlert(onRecordPage: boolean) {
  const { t } = useTranslation()
  const failing = useRecord((s) => s.storageFailed && s.status !== 'idle')

  useEffect(() => {
    if (!failing || onRecordPage) return
    const id = toast.error(t('record.storageFailed'), { position: 'top-center', duration: Infinity })
    return () => void toast.dismiss(id)
  }, [failing, onRecordPage, t])
}
