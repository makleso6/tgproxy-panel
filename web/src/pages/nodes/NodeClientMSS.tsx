import { useState } from 'react';
import { useTranslation } from 'react-i18next';

import { usePatchNode } from '@/api/nodes';
import { ConfirmDialog } from '@/components/common/ConfirmDialog';
import { Button } from '@/components/ui/button';
import { Label } from '@/components/ui/label';
import { toast } from '@/components/ui/toast';
import { ApiError } from '@/lib/api';

import type { ClientMSS, Node } from '@/api/types';

const modes: readonly ClientMSS[] = ['', 'off', 'tspu'];
type MSSNode = Pick<Node, 'id' | 'client_mss' | 'client_mss_supported' | 'behind_haproxy' | 'classic_port'>;

export function NodeClientMSS({ node, canEdit }: { node: MSSNode; canEdit: boolean }) {
  const { t } = useTranslation();
  const patchNode = usePatchNode(node.id);
  const [choice, setChoice] = useState(node.client_mss);
  const [confirming, setConfirming] = useState(false);
  const editable = canEdit && (node.client_mss_supported || node.client_mss !== '');
  const scope = node.behind_haproxy ? 'haproxy' : node.classic_port === 443 ? 'shared' : 'direct';

  const save = async () => {
    try {
      await patchNode.mutateAsync({ client_mss: choice });
      toast.add({ description: t('nodes.mss_saved'), type: 'success' });
    } catch (err) {
      toast.add({ description: err instanceof ApiError ? err.message : t('common.error_generic'), type: 'error' });
    }
  };

  return (
    <div className="space-y-3">
      <div className="max-w-sm space-y-2">
        <Label htmlFor="node-client-mss">{t('nodes.mss_label')}</Label>
        <select
          id="node-client-mss"
          className="ops-select"
          aria-describedby="node-client-mss-scope node-client-mss-help"
          value={choice}
          disabled={!editable || patchNode.isPending}
          onChange={(e) => setChoice(modes[e.currentTarget.selectedIndex])}
        >
          {modes.map((mode) => (
            <option key={mode} value={mode} disabled={mode !== '' && !node.client_mss_supported}>
              {t(`nodes.mss_${mode || 'unmanaged'}`)}
            </option>
          ))}
        </select>
      </div>
      <p id="node-client-mss-scope" className={node.behind_haproxy ? 'text-label text-warn' : 'text-label text-mute'}>
        {t(`nodes.mss_scope_${scope}`)}
      </p>
      <p id="node-client-mss-help" className="max-w-[72ch] text-label text-mute">
        {t(`nodes.mss_hint_${choice || 'unmanaged'}`)}
      </p>
      {canEdit && !node.client_mss_supported && <p className="text-label text-warn">{t('nodes.mss_unsupported')}</p>}
      {editable && (
        <Button type="button" disabled={choice === node.client_mss || patchNode.isPending} onClick={() => setConfirming(true)}>
          {t('common.save')}
        </Button>
      )}
      <ConfirmDialog
        open={confirming}
        onOpenChange={setConfirming}
        title={t('nodes.mss_confirm_title')}
        description={t(choice === '' ? 'nodes.mss_hint_unmanaged' : 'nodes.mss_restart')}
        confirmLabel={t('common.save')}
        onConfirm={save}
      />
    </div>
  );
}
