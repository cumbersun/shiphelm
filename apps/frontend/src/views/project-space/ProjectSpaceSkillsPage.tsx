import styles from './ProjectSpaceManagementRenewal.module.css';
import { useState } from 'react';
import { SpaceSkillManagementTab } from './space-skill/SpaceSkillManagementTab';

/**
 * SkillHub（全局一级入口，不关联空间）。
 * 组织级=组织全员、所有空间可见；个人级=仅创建者可见。
 */
export function ProjectSpaceSkillsPage() {
    const [uploadOpen, setUploadOpen] = useState(false);

    return (
        <div className={`relative flex min-h-0 min-w-0 flex-1 flex-col ${styles.page} project-space-renewal-page`}>
            <SpaceSkillManagementTab uploadOpen={uploadOpen} onUploadOpenChange={setUploadOpen} />
        </div>
    );
}
