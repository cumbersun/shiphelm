const fs = require('fs');
const path = require('path');

const apiPath = path.join(__dirname, 'src/api/requirementApi.ts');
let apiContent = fs.readFileSync(apiPath, 'utf-8');
apiContent = apiContent.replace(
    /target\?: HTMLElement \| \(\(\) => HTMLElement \| null \| undefined\) \| Document;/,
    "target?: any;"
);
fs.writeFileSync(apiPath, apiContent);

const dashboardPath = path.join(__dirname, 'src/views/requirement-lifecycle/DashboardPage.tsx');
let dashboardContent = fs.readFileSync(dashboardPath, 'utf-8');
dashboardContent = dashboardContent.replace(
    /target: \(\) => scrollRef\.current \?\? undefined,/,
    "target: scrollRef,"
);
fs.writeFileSync(dashboardPath, dashboardContent);

console.log('Patched target');
