import java.io.IOException;
import java.io.StringWriter;
import java.lang.management.ManagementFactory;

import javax.management.MBeanServer;
import javax.management.ObjectName;

import com.j256.simplejmx.web.JmxWebHandler;
import com.j256.simplejmx.web.JmxWebPublisher;

/**
 * Check program: registers a bean whose domain holds a single quote, renders the root page of the web handler and
 * reads every anchor's href attribute. Each single-quoted href value must be followed by a space or the end of the
 * tag; a quote from the domain that ends the value early fails the check.
 */
public class DomainLinkCheck {

	public interface ProbeMBean {
		int getValue();
	}

	public static class Probe implements ProbeMBean {
		@Override
		public int getValue() {
			return 1;
		}
	}

	private static class Publisher implements JmxWebPublisher {
		@Override
		public String getRequestPathInfo() {
			return "";
		}

		@Override
		public String getRequestQueryParameter(String paramName) {
			return null;
		}

		@Override
		public void setResponseContentType(String contentType) {
		}

		@Override
		public void setResponseStatusCode(int httpStatusCode) {
		}

		@Override
		public void sendResponseRedirect(String location) {
		}
	}

	public static void main(String[] args) throws Exception {
		String domain = "pd'probe";
		MBeanServer server = ManagementFactory.getPlatformMBeanServer();
		server.registerMBean(new Probe(), new ObjectName(domain + ":type=Probe"));

		StringWriter out = new StringWriter();
		new JmxWebHandler().handle(new Publisher(), out, "");
		String page = out.toString();

		int anchors = 0;
		int from = 0;
		String marker = "<a href='";
		while (true) {
			int start = page.indexOf(marker, from);
			if (start < 0) {
				break;
			}
			int valueStart = start + marker.length();
			int valueEnd = page.indexOf('\'', valueStart);
			if (valueEnd < 0 || valueEnd + 1 >= page.length()) {
				fail("unterminated href at offset " + start, page);
			}
			char next = page.charAt(valueEnd + 1);
			String value = page.substring(valueStart, valueEnd);
			if (next != ' ' && next != '>') {
				fail("href value '" + value + "' is followed by '" + next + "'", page);
			}
			anchors++;
			from = valueEnd + 1;
		}
		String expected = "/d/pd&#39;probe";
		if (!page.contains(marker + expected + "'")) {
			fail("no domain link with href " + expected, page);
		}
		System.out.println("checked " + anchors + " anchors; every href value ends at its own closing quote");
	}

	private static void fail(String why, String page) throws IOException {
		System.out.println(page);
		System.out.println("HREF CUT SHORT BY A QUOTE: " + why);
		System.exit(1);
	}
}
