import { FileUp, Upload } from 'lucide-react'
import { useRef, useState, type DragEvent } from 'react'
import { useTranslation } from 'react-i18next'
import { Link } from 'react-router'
import { toast } from 'sonner'

import { Button } from '@kipit-labs/kipitidy/button'
import {
  Dialog,
  DialogContent,
  DialogDescription,
  DialogFooter,
  DialogHeader,
  DialogTitle,
  DialogTrigger,
} from '@kipit-labs/kipitidy/dialog'
import { useSidebar } from '@kipit-labs/kipitidy/sidebar'
import { codeMessage, errorMessage } from '@/lib/errors'
import { formatNumber } from '@/lib/format'
import { cn, isTrackFile, trackTypes } from '@/lib/utils'

import type { UploadResult } from './api'
import { useUploadHikes } from './useHikes'

export function UploadDialog() {
  const { t } = useTranslation()
  const [open, setOpen] = useState(false)
  const [files, setFiles] = useState<File[]>([])
  const [dragging, setDragging] = useState(false)
  const [planned, setPlanned] = useState(false)
  // What the server said of each of files, once some repeat hikes already imported.
  const [duplicates, setDuplicates] = useState<UploadResult[]>([])
  const inputRef = useRef<HTMLInputElement>(null)
  const upload = useUploadHikes()
  const { setOpenMobile } = useSidebar()

  function addFiles(list: FileList | null) {
    if (!list) return
    const tracks = Array.from(list).filter(isTrackFile)
    if (tracks.length < list.length) toast.warning(t('upload.onlyTracks'))
    setFiles((prev) => [...prev, ...tracks])
  }

  function onDrop(e: DragEvent) {
    e.preventDefault()
    setDragging(false)
    addFiles(e.dataTransfer.files)
  }

  function onOpenChange(next: boolean) {
    setOpen(next)
    if (!next) {
      setFiles([])
      setPlanned(false)
      setDuplicates([])
      upload.reset()
    }
  }

  function submit(force: boolean) {
    upload.mutate({ files, planned, force }, {
      onSuccess: (results) => {
        const ok = results.filter((r) => r.hike).length
        const failed = results.filter((r) => r.error && !r.duplicate)
        if (ok > 0) toast.success(t(planned ? 'upload.importedPlanned' : 'upload.imported', { count: ok }))
        for (const f of failed) toast.error(`${f.filename}: ${codeMessage(f.code, f.params, f.error ?? '')}`)
        const again = results.filter((r) => r.duplicate)
        if (again.length === 0) return onOpenChange(false)
        setFiles(files.filter((_, i) => results[i]?.duplicate))
        setDuplicates(again)
      },
      onError: (err) => toast.error(errorMessage(err, t('upload.failed'))),
    })
  }

  return (
    <Dialog open={open} onOpenChange={onOpenChange}>
      <DialogTrigger asChild>
        <Button className="w-full">
          <Upload />
          {t('upload.trigger')}
        </Button>
      </DialogTrigger>
      <DialogContent>
        <DialogHeader>
          <DialogTitle>{t(duplicates.length ? 'upload.duplicatesTitle' : 'upload.title', { count: duplicates.length })}</DialogTitle>
          <DialogDescription>{t(duplicates.length ? 'upload.duplicatesHint' : 'upload.description', { count: duplicates.length })}</DialogDescription>
        </DialogHeader>

        {duplicates.length > 0 ? (
          <ul className="max-h-60 space-y-2 overflow-y-auto text-sm">
            {duplicates.map((r, i) => (
              <li key={i}>
                <span className="text-muted-foreground block truncate">{r.filename}</span>
                <Link
                  to={`/hikes/${r.duplicate?.id}`}
                  onClick={() => {
                    onOpenChange(false)
                    setOpenMobile(false)
                  }}
                  className="block truncate font-medium underline"
                >
                  {r.duplicate?.name}
                </Link>
              </li>
            ))}
          </ul>
        ) : (
          <>
            <button
              type="button"
              onClick={() => inputRef.current?.click()}
              onDragOver={(e) => {
                e.preventDefault()
                setDragging(true)
              }}
              onDragLeave={() => setDragging(false)}
              onDrop={onDrop}
              className={cn(
                'text-muted-foreground flex flex-col items-center justify-center gap-2 rounded-lg border-2 border-dashed p-8 text-sm transition-colors',
                dragging ? 'border-primary bg-muted' : 'hover:bg-muted/50',
              )}
            >
              <FileUp className="size-8" />
              <span>{t('upload.drop')}</span>
            </button>
            <input
              ref={inputRef}
              type="file"
              accept={trackTypes}
              multiple
              hidden
              onChange={(e) => {
                addFiles(e.target.files)
                e.target.value = ''
              }}
            />

            {files.length > 0 && (
              <ul className="max-h-40 space-y-1 overflow-y-auto text-sm">
                {files.map((f, i) => (
                  <li key={`${f.name}-${i}`} className="flex justify-between gap-2">
                    <span className="truncate">{f.name}</span>
                    <span className="text-muted-foreground shrink-0">{formatNumber(Math.round(f.size / 1024))} KB</span>
                  </li>
                ))}
              </ul>
            )}

            {import.meta.env.MODE === 'demo' && <p className="text-muted-foreground text-xs">{t('demo.upload')}</p>}

            <label className="flex items-start gap-2 text-sm">
              <input type="checkbox" checked={planned} onChange={(e) => setPlanned(e.target.checked)} className="accent-primary mt-0.5" />
              <span>
                {t('upload.planned')}
                <span className="text-muted-foreground block text-xs">{t('upload.plannedHint')}</span>
              </span>
            </label>
          </>
        )}

        <DialogFooter>
          <Button variant="outline" onClick={() => onOpenChange(false)}>
            {t(duplicates.length ? 'upload.skip' : 'common.cancel')}
          </Button>
          <Button onClick={() => submit(duplicates.length > 0)} disabled={files.length === 0 || upload.isPending}>
            {upload.isPending ? t('upload.importing') : duplicates.length ? t('upload.importAnyway') : files.length ? t('upload.importCount', { count: files.length }) : t('upload.import')}
          </Button>
        </DialogFooter>
      </DialogContent>
    </Dialog>
  )
}
