import { test, expect } from '@playwright/test';

test('positions each visible question at one third and respects manual scrolling', async ({
  page
}) => {
  await page.route('**/conversation.html', (route) =>
    route.fulfill({
      contentType: 'text/html',
      body: `
    <main class="diagnosis-message-list-f" style="height:600px;box-sizing:border-box"></main>
    <script type="module">
      import '/opsseek/src/features/diagnosis/diagnosis.css';
      import {followDiagnosisQuestion} from '/opsseek/src/features/diagnosis/diagnosisScroll.ts';
      const list=document.querySelector('main');
      const action=followDiagnosisQuestion(list,{generating:false});
      document.querySelector('button').onclick=()=>{
        const question=String(list.childElementCount);
        const prompt=document.createElement('article');
        prompt.className='diagnosis-message-f user';
        prompt.dataset.diagnosisMessageId=question;
        prompt.textContent='Question';
        const answer=document.createElement('article');
        answer.className='diagnosis-message-f assistant';
        answer.textContent='Answer';
        list.append(prompt,answer);
        action.update({session:'session',question,generating:true});
      };
    </script><button>Send</button>`
    })
  );
  await page.goto('conversation.html');
  const list = page.locator('main');
  const send = async () => {
    await page.getByRole('button').click();
    await expect
      .poll(() =>
        list
          .locator('.user')
          .last()
          .evaluate(
            (el) =>
              el.getBoundingClientRect().top -
              el.parentElement!.getBoundingClientRect().top
          )
      )
      .toBeCloseTo(200, 0);
  };
  await send();
  await send();
  const answer = list.locator('.assistant').last();
  await answer.evaluate((el) => (el.style.height = '1000px'));
  await expect
    .poll(() =>
      list.evaluate((el) => el.scrollHeight - el.clientHeight - el.scrollTop)
    )
    .toBe(0);
  await list.evaluate((el) => (el.scrollTop -= 100));
  await page.waitForFunction(
    () => new Promise((resolve) => requestAnimationFrame(() => resolve(true)))
  );
  const previous = await list.evaluate((el) => el.scrollTop);
  await answer.evaluate((el) => (el.style.height = '1200px'));
  await expect
    .poll(() =>
      list.evaluate((el) => el.scrollHeight - el.scrollTop - el.clientHeight)
    )
    .toBe(300);
  expect(await list.evaluate((el) => el.scrollTop)).toBe(previous);
  await send();
});
